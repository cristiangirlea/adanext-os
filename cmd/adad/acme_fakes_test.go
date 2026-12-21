package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cristiangirlea/ada-os/internal/api"
	"github.com/cristiangirlea/ada-os/internal/store"
)

// fakeACME is an ACME server in the shape RFC 8555 gives, enough for one account's orders: it
// checks what the client sends rather than its signatures, and validates a dns-01 challenge by
// reading the fake DNS.
type fakeACME struct {
	t       *testing.T
	ca      *testCA
	clock   *testClock
	host    string
	present func(name string) []string // the TXT values public DNS answers for name
	srv     *httptest.Server

	mu             sync.Mutex
	nonce          int
	accounts       []string // the thumbprints of the account keys registered, in order
	thumb          string
	orders         []*fakeOrder
	failOrder      bool          // newOrder is refused
	failValidation bool          // every challenge is found invalid
	lifetime       time.Duration // of each issued certificate
	certKeys       [][]byte      // each CSR's public key, DER
	accepted       int           // the dns-01 challenges the client asked to validate
	issueName      string        // when set, the name issued instead of the host's
	issueFrom      time.Duration // the issued certificate's start, from now
}

type fakeOrder struct {
	n         int
	authz     string // pending, valid or invalid
	finalized bool
}

func newFakeACME(t *testing.T, ca *testCA, clock *testClock, host string) *fakeACME {
	f := &fakeACME{t: t, ca: ca, clock: clock, host: host, lifetime: 90 * 24 * time.Hour}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeACME) directory() string { return f.srv.URL + "/dir" }

func (f *fakeACME) orderCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.orders)
}

func (f *fakeACME) set(fn func(*fakeACME)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func b64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

func (f *fakeACME) reply(w http.ResponseWriter, status int, v any) {
	f.nonce++
	w.Header().Set("Replay-Nonce", "nonce-"+strconv.Itoa(f.nonce))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeACME) problem(w http.ResponseWriter, status int, kind, detail string) {
	f.nonce++
	w.Header().Set("Replay-Nonce", "nonce-"+strconv.Itoa(f.nonce))
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"type": "urn:ietf:params:acme:error:" + kind, "detail": detail})
}

func (f *fakeACME) orderJSON(o *fakeOrder) map[string]any {
	status := "pending"
	switch {
	case o.finalized:
		status = "valid"
	case o.authz == "valid":
		status = "ready"
	case o.authz == "invalid":
		status = "invalid"
	}
	v := map[string]any{"status": status, "identifiers": []map[string]string{{"type": "dns", "value": f.host}}, "authorizations": []string{f.srv.URL + "/authz/" + strconv.Itoa(o.n)}, "finalize": f.srv.URL + "/finalize/" + strconv.Itoa(o.n)}
	if o.finalized {
		v["certificate"] = f.srv.URL + "/cert/" + strconv.Itoa(o.n)
	}
	return v
}

func (f *fakeACME) challengeToken(o *fakeOrder) string { return "token-" + strconv.Itoa(o.n) }

func (f *fakeACME) authzJSON(o *fakeOrder) map[string]any {
	n := strconv.Itoa(o.n)
	chal := func(kind, path string) map[string]any {
		status := o.authz
		return map[string]any{"type": kind, "url": f.srv.URL + path + n, "token": f.challengeToken(o), "status": status}
	}
	return map[string]any{"status": o.authz, "identifier": map[string]string{"type": "dns", "value": f.host}, "challenges": []map[string]any{chal("http-01", "/http-chal/"), chal("dns-01", "/chal/")}}
}

func (f *fakeACME) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/dir" {
		f.reply(w, 200, map[string]any{"newNonce": f.srv.URL + "/nonce", "newAccount": f.srv.URL + "/new-account", "newOrder": f.srv.URL + "/new-order", "revokeCert": f.srv.URL + "/revoke", "keyChange": f.srv.URL + "/key-change", "meta": map[string]any{"termsOfService": f.srv.URL + "/terms"}})
		return
	}
	if r.URL.Path == "/nonce" {
		f.nonce++
		w.Header().Set("Replay-Nonce", "nonce-"+strconv.Itoa(f.nonce))
		w.WriteHeader(200)
		return
	}
	if r.Method != http.MethodPost {
		f.t.Errorf("fake ACME: %s %s", r.Method, r.URL.Path)
		f.problem(w, 405, "malformed", "method")
		return
	}
	var jws struct{ Protected, Payload string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&jws); err != nil {
		f.t.Errorf("fake ACME: body: %v", err)
		f.problem(w, 400, "malformed", "body")
		return
	}
	header, _ := base64.RawURLEncoding.DecodeString(jws.Protected)
	payload, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
	var protected struct {
		Alg string
		JWK *struct{ Crv, Kty, X, Y string }
		KID string
	}
	if err := json.Unmarshal(header, &protected); err != nil || protected.Alg != "ES256" {
		f.t.Errorf("fake ACME: the account key signs with %q, not ES256 on P-256", protected.Alg)
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	order := func() *fakeOrder {
		if len(parts) != 2 {
			return nil
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil || n < 1 || n > len(f.orders) {
			return nil
		}
		return f.orders[n-1]
	}
	switch parts[0] {
	case "new-account":
		if protected.JWK == nil || protected.JWK.Crv != "P-256" || protected.JWK.Kty != "EC" {
			f.t.Errorf("fake ACME: the account key is not P-256: %s", header)
			f.problem(w, 400, "badPublicKey", "P-256 only")
			return
		}
		sum := sha256.Sum256([]byte(`{"crv":"P-256","kty":"EC","x":"` + protected.JWK.X + `","y":"` + protected.JWK.Y + `"}`))
		thumb := b64(sum[:])
		w.Header().Set("Location", f.srv.URL+"/acct/1")
		status := 201
		if slices.Contains(f.accounts, thumb) {
			status = 200
		}
		f.accounts = append(f.accounts, thumb)
		f.thumb = thumb
		f.reply(w, status, map[string]any{"status": "valid"})
	case "new-order":
		var req struct {
			Identifiers []struct{ Type, Value string }
		}
		_ = json.Unmarshal(payload, &req)
		if len(req.Identifiers) != 1 || req.Identifiers[0].Type != "dns" || req.Identifiers[0].Value != f.host {
			f.t.Errorf("fake ACME: an order for %+v", req.Identifiers)
		}
		if f.failOrder {
			f.problem(w, 403, "rejectedIdentifier", "the order is refused")
			return
		}
		o := &fakeOrder{n: len(f.orders) + 1, authz: "pending"}
		f.orders = append(f.orders, o)
		w.Header().Set("Location", f.srv.URL+"/order/"+strconv.Itoa(o.n))
		f.reply(w, 201, f.orderJSON(o))
	case "order":
		if o := order(); o != nil {
			f.reply(w, 200, f.orderJSON(o))
			return
		}
		f.problem(w, 404, "malformed", "no order")
	case "authz":
		if o := order(); o != nil {
			f.reply(w, 200, f.authzJSON(o))
			return
		}
		f.problem(w, 404, "malformed", "no authorization")
	case "chal":
		o := order()
		if o == nil {
			f.problem(w, 404, "malformed", "no challenge")
			return
		}
		f.accepted++
		sum := sha256.Sum256([]byte(f.challengeToken(o) + "." + f.thumb))
		want := b64(sum[:])
		// The present callback reads the fake DNS, which has its own lock.
		f.mu.Unlock()
		found := slices.Contains(f.present("_acme-challenge."+f.host), want)
		f.mu.Lock()
		o.authz = "invalid"
		if found && !f.failValidation {
			o.authz = "valid"
		}
		f.reply(w, 200, map[string]any{"type": "dns-01", "url": f.srv.URL + r.URL.Path, "token": f.challengeToken(o), "status": o.authz})
	case "finalize":
		o := order()
		if o == nil || o.authz != "valid" {
			f.problem(w, 403, "orderNotReady", "not ready")
			return
		}
		var req struct{ CSR string }
		_ = json.Unmarshal(payload, &req)
		der, _ := base64.RawURLEncoding.DecodeString(req.CSR)
		csr, err := x509.ParseCertificateRequest(der)
		if err != nil {
			f.t.Errorf("fake ACME: CSR: %v", err)
			f.problem(w, 400, "badCSR", "csr")
			return
		}
		key, ok := csr.PublicKey.(*ecdsa.PublicKey)
		if !ok || key.Curve != elliptic.P256() {
			f.t.Errorf("fake ACME: the certificate key is not P-256")
		}
		if !slices.Equal(csr.DNSNames, []string{f.host}) {
			f.t.Errorf("fake ACME: the CSR names %v", csr.DNSNames)
		}
		pub, _ := x509.MarshalPKIXPublicKey(csr.PublicKey)
		f.certKeys = append(f.certKeys, pub)
		o.finalized = true
		w.Header().Set("Location", f.srv.URL+"/order/"+strconv.Itoa(o.n))
		f.reply(w, 200, f.orderJSON(o))
	case "cert":
		o := order()
		if o == nil || !o.finalized {
			f.problem(w, 404, "malformed", "no certificate")
			return
		}
		f.nonce++
		w.Header().Set("Replay-Nonce", "nonce-"+strconv.Itoa(f.nonce))
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		w.Write(f.issue(len(f.certKeys) - 1))
	default:
		f.t.Errorf("fake ACME: POST %s", r.URL.Path)
		f.problem(w, 404, "malformed", "unknown")
	}
}

// issue signs the n-th CSR's key for the host from the fake clock's now.
func (f *fakeACME) issue(n int) []byte {
	pub, err := x509.ParsePKIXPublicKey(f.certKeys[n])
	if err != nil {
		f.t.Fatal(err)
	}
	now := f.clock.Now().Add(f.issueFrom)
	name := f.host
	if f.issueName != "" {
		name = f.issueName
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(int64(n + 100)), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, NotBefore: now, NotAfter: now.Add(f.lifetime), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, f.ca.cert, pub, f.ca.key)
	if err != nil {
		f.t.Fatal(err)
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.ca.cert.Raw})...)
}

// fakeDNS is the DNS provider's API for one zone. Any call other than listing, creating or
// deleting the challenge TXT record of the configured host on the configured zone, or without the
// token, fails the test.
type fakeDNS struct {
	t                 *testing.T
	srv               *httptest.Server
	zone, token, host string

	mu         sync.Mutex
	records    map[string]string // id → TXT value
	next       int
	calls      []string // method and path of each call
	failList   bool
	failDelete bool
	failCreate bool
	echo       bool // a failure's answer echoes the request's Authorization header
	refuse     bool // any call at all fails the test
	redirect   bool // every call is answered 307 to another path on this host
	hang       bool // every call waits until the client gives up
	plain404   bool // a delete is answered 404 without the provider's record-missing code
	hanging    int  // the calls waiting now
	redirected int  // the calls that reached the redirect's target

	hangCreate func() // when set, the next create makes the record, calls this, then waits until the client gives up
}

func newFakeDNS(t *testing.T, host string) *fakeDNS {
	f := &fakeDNS{t: t, zone: strings.Repeat("0a", 16), token: "Tok_" + strings.Repeat("x7-Q", 10), host: host, records: map[string]string{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDNS) base() string { return f.srv.URL + "/client/v4" }

func (f *fakeDNS) name() string { return "_acme-challenge." + f.host }

func (f *fakeDNS) set(fn func(*fakeDNS)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

// values is what public DNS answers for name: the record values when name is the challenge's.
func (f *fakeDNS) values(name string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	if name != f.name() {
		return out
	}
	for _, v := range f.records {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

func (f *fakeDNS) lookup(_ context.Context, name string) ([]string, error) {
	return f.values(name), nil
}

func (f *fakeDNS) add(value string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	id := fmt.Sprintf("%032x", f.next)
	f.records[id] = value
	return id
}

// sawCreate says whether a create call reached the provider.
func (f *fakeDNS) sawCreate() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, "POST ") {
			return true
		}
	}
	return false
}

func (f *fakeDNS) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeDNS) fail(w http.ResponseWriter, r *http.Request, status int) {
	message := "the request failed"
	if f.echo {
		message = "refused: Authorization: " + r.Header.Get("Authorization") + " (" + f.token + ")"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 10000, "message": message}}, "result": nil})
}

func (f *fakeDNS) ok(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "result": result})
}

func (f *fakeDNS) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if f.hang {
		f.hanging++
		f.mu.Unlock()
		<-r.Context().Done()
		f.mu.Lock()
		f.hanging--
		f.mu.Unlock()
		return
	}
	defer f.mu.Unlock()
	if r.URL.Path == "/elsewhere" {
		f.redirected++
		f.ok(w, []any{})
		return
	}
	if f.redirect {
		f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		return
	}
	f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
	if f.refuse {
		f.t.Errorf("fake DNS: a call while none is allowed: %s %s", r.Method, r.URL.RequestURI())
	}
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		f.t.Errorf("fake DNS: a call without the token: %s %s", r.Method, r.URL.Path)
		f.fail(w, r, 403)
		return
	}
	prefix := "/client/v4/zones/" + f.zone + "/dns_records"
	switch {
	case r.Method == http.MethodGet && r.URL.Path == prefix:
		q := r.URL.Query()
		if len(q) != 2 || q.Get("type") != "TXT" || q.Get("name") != f.name() {
			f.t.Errorf("fake DNS: a listing other than the challenge record's: %s", r.URL.RawQuery)
			f.fail(w, r, 400)
			return
		}
		if f.failList {
			f.fail(w, r, 500)
			return
		}
		out := []map[string]string{}
		ids := []string{}
		for id := range f.records {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			// As the provider answers it: the TXT value in quotes.
			out = append(out, map[string]string{"id": id, "type": "TXT", "name": f.name(), "content": `"` + f.records[id] + `"`})
		}
		f.ok(w, out)
	case r.Method == http.MethodPost && r.URL.Path == prefix && len(r.URL.Query()) == 0:
		var body struct {
			Type, Name, Content string
		}
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil || body.Type != "TXT" || body.Name != f.name() || body.Content == "" {
			f.t.Errorf("fake DNS: a record other than the challenge's: %s", data)
			f.fail(w, r, 400)
			return
		}
		if f.failCreate {
			f.fail(w, r, 403)
			return
		}
		f.next++
		id := fmt.Sprintf("%032x", f.next)
		f.records[id] = body.Content
		if hanging := f.hangCreate; hanging != nil {
			f.hangCreate = nil
			f.mu.Unlock()
			hanging()
			<-r.Context().Done()
			f.mu.Lock()
			return
		}
		f.ok(w, map[string]string{"id": id, "type": "TXT", "name": f.name(), "content": body.Content})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, prefix+"/") && len(r.URL.Query()) == 0:
		id := strings.TrimPrefix(r.URL.Path, prefix+"/")
		if f.plain404 {
			f.fail(w, r, 404)
			return
		}
		if f.failDelete {
			f.fail(w, r, 500)
			return
		}
		if _, ok := f.records[id]; !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 81044, "message": "Record does not exist."}}})
			return
		}
		delete(f.records, id)
		f.ok(w, map[string]string{"id": id})
	default:
		f.t.Errorf("fake DNS: a call other than the challenge record's: %s %s", r.Method, r.URL.RequestURI())
		f.fail(w, r, 400)
	}
}

// syncBuffer is a log the issuer and the test read at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// acmeFixture is a web listener with an issuer against the fake ACME server and the fake DNS,
// over one store, on the fake clock; nothing runs until the test calls the issuer.
type acmeFixture struct {
	handler func(name, origin string) http.Handler // the network channel; echoHandler by default
	dir     string
	clock   *testClock
	ca      *testCA
	acme    *fakeACME
	dns     *fakeDNS
	store   *store.Store
	log     *syncBuffer
	address string
	l       *webListener
	i       *issuer
}

func newACMEFixture(t *testing.T, change ...func(*acmeFixture)) *acmeFixture {
	t.Helper()
	clock := &testClock{now: testNow}
	ca := newTestCA(t)
	f := &acmeFixture{handler: echoHandler, dir: filepath.Join(t.TempDir(), "config"), clock: clock, ca: ca, log: &syncBuffer{}, address: freeAddress(t)}
	f.acme = newFakeACME(t, ca, clock, testHost)
	f.dns = newFakeDNS(t, testHost)
	f.acme.present = f.dns.values
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "adanext.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.store = s
	for _, c := range change {
		c(f)
	}
	f.restart(t)
	if _, err := f.l.Configure(context.Background(), api.ListenerSetting{Enabled: true, Address: f.address, Name: testHost}); err != nil {
		t.Fatal(err)
	}
	return f
}

// restart is a new coordinator's listener and issuer over the same directory and store.
func (f *acmeFixture) restart(t *testing.T) {
	t.Helper()
	if f.l != nil {
		f.l.Close()
	}
	f.l = newWebListener(f.dir, f.clock.Now, f.handler, f.log)
	f.i = newIssuer(issuerConfig{dir: filepath.Join(f.dir, "acme"), store: f.store, clock: f.clock.Now, directory: f.acme.directory(), dnsBase: f.dns.base(), client: f.acme.srv.Client(), lookupTXT: f.dns.lookup, log: f.log})
	// One client trusting both fake servers' certificates.
	pool := x509.NewCertPool()
	pool.AddCert(f.acme.srv.Certificate())
	pool.AddCert(f.dns.srv.Certificate())
	f.i.client = &http.Client{Transport: &http.Transport{TLSClientConfig: tlsConfigFor(pool)}, Timeout: 10 * time.Second}
	f.i.propagationPoll = time.Second
	f.l.useIssuer(f.i)
	f.l.start()
	t.Cleanup(f.l.Close)
}

// installToken installs the fake DNS's token and zone through the owner's route.
func (f *acmeFixture) installToken(t *testing.T) api.ListenerStatus {
	t.Helper()
	status, err := f.l.InstallDNSToken(context.Background(), chosen(t, []byte(f.dns.token+"\n")), f.dns.zone)
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func (f *acmeFixture) notices(kind string) []api.Notice {
	out := []api.Notice{}
	for _, n := range f.l.Status().Issuance.Notices {
		if n.Kind == kind {
			out = append(out, n)
		}
	}
	return out
}

func (f *acmeFixture) openIntents(t *testing.T) []store.ChallengeIntent {
	t.Helper()
	open, err := f.store.OpenChallengeIntents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return open
}

// issuanceDeadline passes when the test says, so that however slow the steps before it are, it
// falls in the step under test.
type issuanceDeadline struct {
	context.Context // the parent: its end is the issuance's too
	done            chan struct{}

	mu  sync.Mutex
	err error
}

func (d *issuanceDeadline) Done() <-chan struct{} { return d.done }

func (d *issuanceDeadline) Err() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.err
}

func (d *issuanceDeadline) end(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err == nil {
		d.err = err
		close(d.done)
	}
}

// deadlineByHand replaces the issuance's time limit with one that passes when the returned
// function is called, during an issuance.
func (f *acmeFixture) deadlineByHand() (pass func()) {
	var current atomic.Pointer[issuanceDeadline]
	f.i.withTimeout = func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		d := &issuanceDeadline{Context: ctx, done: make(chan struct{})}
		stop := context.AfterFunc(ctx, func() { d.end(ctx.Err()) })
		current.Store(d)
		return d, func() { stop(); d.end(context.Canceled) }
	}
	return func() { current.Load().end(context.DeadlineExceeded) }
}

func tlsConfigFor(pool *x509.CertPool) *tls.Config {
	return &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
}

// fakeTimers are the issuer's timers on the test clock: a wait fires once the clock passes it.
// Like a monotonic timer, a wait counts only the time advance passes, not a jump of the wall clock.
type fakeTimers struct {
	clock *testClock
	mu    sync.Mutex
	mono  time.Duration // the time advance has passed
	waits []fakeWait
	armed int // the waits asked for so far
}

type fakeWait struct {
	at time.Duration
	ch chan time.Time
}

func newFakeTimers(clock *testClock) *fakeTimers { return &fakeTimers{clock: clock} }

func (f *fakeTimers) after(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.armed++
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- f.clock.Now()
		return ch
	}
	f.waits = append(f.waits, fakeWait{f.mono + d, ch})
	return ch
}

func (f *fakeTimers) armedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.armed
}

func (f *fakeTimers) waiting() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.waits)
}

func (f *fakeTimers) advance(d time.Duration) {
	f.clock.Advance(d)
	now := f.clock.Now()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mono += d
	kept := f.waits[:0]
	for _, w := range f.waits {
		if f.mono < w.at {
			kept = append(kept, w)
			continue
		}
		w.ch <- now
	}
	f.waits = kept
}
