package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/cristiangirlea/ada-os/internal/api"
	"github.com/cristiangirlea/ada-os/internal/artifact"
	"github.com/cristiangirlea/ada-os/internal/store"
)

// defaultACMEDirectory is the production ACME directory; a constructor argument, so tests use a fake.
const defaultACMEDirectory = "https://acme-v02.api.letsencrypt.org/directory"

// The schedule: renewal 30 days before expiry; under 60 days of lifetime, at half the lifetime
// if that comes first, or when 30 days before expiry falls before the start; failures retried
// after 1 hour doubling to 24; the expiry warning from 14 days before.
const (
	renewBefore     = 30 * 24 * time.Hour
	shortLifetime   = 60 * 24 * time.Hour
	failureFirst    = time.Hour
	failureMax      = 24 * time.Hour
	expiryWarning   = 14 * 24 * time.Hour
	cleanupFirst    = time.Minute
	cleanupMax      = time.Hour
	foreignRecheck  = time.Hour
	minimumWait     = time.Second
	maximumWait     = time.Hour // a timer stops while the host sleeps: the wall clock is reread at least this often
	issuanceTimeout = 15 * time.Minute
)

// errStopped is a test step's stop: the issuance ends there as a crash would, recording nothing.
var errStopped = errors.New("stopped at a test step")

// errSettingChanged ends an issuance whose host or zone changed under it; nothing is recorded,
// and the next pass uses the new setting.
var errSettingChanged = errors.New("the setting changed during the issuance")

// intentStore keeps the challenge intents durably.
type intentStore interface {
	OpenChallengeIntent(ctx context.Context, in store.ChallengeIntent, at time.Time) error
	SetChallengeRecord(ctx context.Context, id, recordID string) error
	DeferChallengeCleanup(ctx context.Context, id string, next time.Time) error
	CloseChallengeIntent(ctx context.Context, id string, at time.Time) error
	OpenChallengeIntents(ctx context.Context) ([]store.ChallengeIntent, error)
}

type issuerConfig struct {
	dir       string                               // <configuration directory>/acme
	store     intentStore                          // the challenge intents
	clock     func() time.Time                     // the coordinator's clock
	after     func(time.Duration) <-chan time.Time // every wait, on the clock above
	directory string                               // the ACME directory URL
	dnsBase   string                               // the DNS provider's API base
	client    *http.Client                         // for both
	lookupTXT func(ctx context.Context, name string) ([]string, error)
	log       io.Writer
}

type withTimeoutFunc = func(context.Context, time.Duration) (context.Context, context.CancelFunc)

// issuer obtains the listener's certificate through ACME's DNS-01 challenge and renews it, with
// its own timers for the challenge records' cleanup.
type issuer struct {
	issuerConfig
	propagationTimeout time.Duration
	propagationPoll    time.Duration
	issueTimeout       time.Duration                      // bounds one issuance
	withTimeout        withTimeoutFunc                    // test seam: starts that bound; context.WithTimeout otherwise
	cleanupTimeout     time.Duration                      // bounds one record's cleanup
	step               func(string) error                 // test seam: called at each named point; an error stops there
	served             func() *tlsPair                    // the pair the listener serves, nil when none
	install            func(certPEM, keyPEM []byte) error // installs an issued pair as the listener's
	kick               chan struct{}

	mu            sync.Mutex
	name, address string      // the listener's setting
	dns           *dnsSetting // nil while no token is installed
	state         acmeState
	issuing       bool
	foreign       *api.Notice // records at the challenge name no intent holds
	foreignCheck  time.Time   // when the challenge name is listed again for them; zero when none
	pending       *api.Notice // intents whose cleanup failed at least once
	// cleanupHold keeps a tried intent off the timer in memory too, so a store that refuses writes
	// cannot leave a past retry time that the loop would act on every second.
	cleanupHold  map[string]time.Time
	cleanupTries map[string]int // tries counted in memory, so the hold still grows while writes fail
}

// dnsSetting is dns.json: the zone the owner typed and when the token was installed.
type dnsSetting struct {
	ZoneID      string `json:"zone_id"`
	InstalledAt string `json:"token_installed_at"`
}

// acmeState is state.json, kept across restarts.
type acmeState struct {
	LastSuccess    string       `json:"last_success"`
	LastFailure    *acmeFailure `json:"last_failure"`
	BackoffSeconds int64        `json:"backoff_seconds"`
	NextTry        string       `json:"next_try"`
}

type acmeFailure struct {
	At      string `json:"at"`
	Step    string `json:"step"`
	Message string `json:"message"`
}

// stepMessages name each failed step in plain words; none holds a token, a header or a path.
var stepMessages = map[string]string{
	"token":       "The DNS token file could not be used: it must be readable by this account alone and hold only the token. Choose the token file again.",
	"account":     "The certificate authority did not accept adad's account.",
	"order":       "The certificate authority did not accept the certificate order.",
	"dns_create":  "The challenge record could not be created at the DNS provider.",
	"propagation": "The challenge record did not appear in public DNS within two minutes.",
	"validation":  "The certificate authority could not validate the challenge record.",
	"finalize":    "The certificate authority did not issue the certificate.",
	"install":     "The issued certificate could not be installed.",
}

func newIssuer(cfg issuerConfig) *issuer {
	if cfg.clock == nil {
		cfg.clock = time.Now
	}
	if cfg.after == nil {
		cfg.after = time.After
	}
	if cfg.directory == "" {
		cfg.directory = defaultACMEDirectory
	}
	if cfg.dnsBase == "" {
		cfg.dnsBase = defaultDNSBase
	}
	if cfg.client == nil {
		cfg.client = &http.Client{Timeout: time.Minute}
	}
	if cfg.lookupTXT == nil {
		cfg.lookupTXT = publicLookupTXT
	}
	if cfg.log == nil {
		cfg.log = io.Discard
	}
	i := &issuer{issuerConfig: cfg, propagationTimeout: 2 * time.Minute, propagationPoll: 5 * time.Second, issueTimeout: issuanceTimeout, withTimeout: context.WithTimeout, cleanupTimeout: time.Minute, kick: make(chan struct{}, 1)}
	i.served = func() *tlsPair { return nil }
	i.install = func([]byte, []byte) error { return errors.New("no listener") }
	i.loadDNS()
	i.loadState()
	return i
}

// publicLookupTXT asks a public resolver, so the answer is what the certificate authority sees
// rather than a home resolver's.
func publicLookupTXT(ctx context.Context, name string) ([]string, error) {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, "1.1.1.1:53")
	}}
	return r.LookupTXT(ctx, name)
}

func (i *issuer) at(step string) error {
	if i.step != nil {
		return i.step(step)
	}
	return nil
}

func (i *issuer) logf(format string, args ...any) {
	fmt.Fprintf(i.log, "adad: certificate issuance: "+format+"\n", args...)
}

func (i *issuer) tokenPath() string { return filepath.Join(i.dir, "cloudflare.token") }

func (i *issuer) loadDNS() {
	data, err := readPrivate(filepath.Join(i.dir, "dns.json"), maxSmallBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var s dnsSetting
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err == nil && !api.ValidZoneID(s.ZoneID) {
		err = errors.New("the zone id is malformed")
	}
	if err != nil {
		i.logf("dns.json: %v", err)
		return
	}
	// The token file is checked at each issuance; here only that it is there.
	if _, err := os.Lstat(i.tokenPath()); err != nil {
		return
	}
	i.dns = &s
}

func (i *issuer) loadState() {
	data, err := readPrivate(filepath.Join(i.dir, "state.json"), maxSmallBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(data, &i.state)
	}
	if err != nil {
		i.logf("state.json: %v", err)
		i.state = acmeState{}
	}
}

// saveStateLocked writes state.json owner-only and atomically.
func (i *issuer) saveStateLocked() {
	data, err := json.Marshal(i.state)
	if err == nil {
		err = i.privateDirs()
	}
	if err == nil {
		err = writeAtomic(i.dir, "state.json", data)
	}
	if err != nil {
		i.logf("state.json could not be saved: %v", err)
	}
}

func (i *issuer) privateDirs() error {
	for _, dir := range []string{filepath.Dir(i.dir), i.dir} {
		if err := artifact.PrivateDirectory(dir); err != nil {
			return err
		}
	}
	return nil
}

// wake has the loop look at the schedule again.
func (i *issuer) wake() {
	select {
	case i.kick <- struct{}{}:
	default:
	}
}

// setListener is the listener's name and address, as its setting has them now.
func (i *issuer) setListener(name, address string) {
	i.mu.Lock()
	changed := i.name != name || i.address != address
	i.name, i.address = name, address
	i.mu.Unlock()
	if changed {
		i.wake()
	}
}

func (i *issuer) enabledLocked() bool { return i.dns != nil && i.name != "" && i.address != "" }

// dueLocked is when issuance is next due, false while it is off: the failure's retry while one is
// pending, at once without a valid pair, else the renewal time.
func (i *issuer) dueLocked(now time.Time) (time.Time, bool) {
	if !i.enabledLocked() {
		return time.Time{}, false
	}
	if renewal, ok := i.coveredLocked(now); ok {
		return renewal, true
	}
	if i.state.LastFailure != nil && i.state.NextTry != "" {
		if next, err := time.Parse(time.RFC3339Nano, i.state.NextTry); err == nil {
			return next, true
		}
	}
	p := i.served()
	if p == nil || p.check(i.name, now) != nil {
		return now, true
	}
	return renewalAt(p.leaf), true
}

// coveredLocked is the served pair's renewal time while that pair is valid for the name and not
// yet due: a pending retry or failure does not outrank it.
func (i *issuer) coveredLocked(now time.Time) (time.Time, bool) {
	p := i.served()
	if p == nil || p.check(i.name, now) != nil {
		return time.Time{}, false
	}
	renewal := renewalAt(p.leaf)
	return renewal, now.Before(renewal)
}

// renewalAt is 30 days before expiry; for a lifetime under 60 days, that or half the lifetime,
// whichever comes first, and half the lifetime when 30 days before expiry is not after its start.
func renewalAt(leaf *x509.Certificate) time.Time {
	lifetime := leaf.NotAfter.Sub(leaf.NotBefore)
	before := leaf.NotAfter.Add(-renewBefore)
	if lifetime >= shortLifetime {
		return before
	}
	half := leaf.NotBefore.Add(lifetime / 2)
	if before.After(leaf.NotBefore) && before.Before(half) {
		return before
	}
	return half
}

// cleanupBackoff is the wait after a cleanup's attempts-th failure: from 1 minute, doubling to 1 hour.
func cleanupBackoff(attempts int) time.Duration {
	if attempts >= 6 {
		return cleanupMax
	}
	return min(cleanupFirst<<attempts, cleanupMax)
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func shown(t time.Time) string { return t.UTC().Format(time.RFC3339) }
func reshow(value string) string {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return shown(t)
	}
	return ""
}

// status is the issuance as the owner sees it; certificate is the installed pair's description.
func (i *issuer) status(certificate *api.ListenerCertificate) api.ListenerIssuance {
	i.mu.Lock()
	defer i.mu.Unlock()
	now := i.clock()
	out := api.ListenerIssuance{State: "off", LastSuccess: reshow(i.state.LastSuccess)}
	if i.dns != nil {
		out.ZoneID, out.TokenInstalledAt = i.dns.ZoneID, reshow(i.dns.InstalledAt)
	}
	due, enabled := i.dueLocked(now)
	if enabled {
		out.Enabled, out.State, out.NextRenewal = true, "idle", shown(due)
		if _, covered := i.coveredLocked(now); i.state.LastFailure != nil && !covered {
			out.State = "failed"
		}
		if i.issuing {
			out.State = "issuing"
		}
	}
	out.Notices = i.noticesLocked(now, certificate, due, enabled)
	return out
}

func (i *issuer) noticesLocked(now time.Time, certificate *api.ListenerCertificate, due time.Time, enabled bool) []api.Notice {
	out := []api.Notice{}
	if _, covered := i.coveredLocked(now); i.state.LastFailure != nil && !covered {
		f := i.state.LastFailure
		kind := "renewal_failed"
		if f.Step == "token" {
			kind = "token_refused"
		}
		n := api.Notice{ID: kind + "-" + noticeID(f.At), Kind: kind, At: reshow(f.At), Step: f.Step, Message: f.Message}
		// No retry is coming while issuance is off.
		if enabled {
			n.NextRetry = reshow(i.state.NextTry)
		}
		out = append(out, n)
	}
	if certificate != nil {
		if notAfter, err := time.Parse(time.RFC3339, certificate.NotAfter); err == nil && !now.Before(notAfter.Add(-expiryWarning)) {
			from := notAfter.Add(-expiryWarning)
			message := "The certificate expires on " + notAfter.UTC().Format("2006-01-02 15:04") + " UTC and has not been renewed yet."
			if !now.Before(notAfter) {
				message = "The certificate expired on " + notAfter.UTC().Format("2006-01-02 15:04") + " UTC; the network listener refuses connections until a renewal succeeds."
			}
			n := api.Notice{ID: "expiry_warning-" + noticeID(stamp(from)), Kind: "expiry_warning", At: shown(from), Message: message}
			if enabled {
				n.NextRetry = shown(due)
			}
			out = append(out, n)
		}
	}
	for _, n := range []*api.Notice{i.pending, i.foreign} {
		if n != nil {
			out = append(out, *n)
		}
	}
	return out
}

func noticeID(at string) string {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return "0"
	}
	return fmt.Sprintf("%d", t.UnixMilli())
}

var tokenShape = regexp.MustCompile(`^[A-Za-z0-9_-]{20,200}$`)

var errTokenInvalid = &api.ListenerError{Code: "token_invalid", Message: "The token file was refused: it must be an existing regular file, not a link, of at most 1 MiB, holding only the token (20 to 200 letters, digits, '-' or '_')."}

// installToken copies the token from the file the owner chose, owner-only, with the zone id.
func (i *issuer) installToken(path, zone string) error {
	zone = strings.ToLower(zone)
	if !api.ValidZoneID(zone) {
		return &api.ListenerError{Code: "zone_invalid", Message: "The zone id must be 32 hex characters, as the zone's overview page shows it."}
	}
	f, err := openSource(path)
	if err != nil {
		return errTokenInvalid
	}
	data, err := readLimited(f, maxPEMBytes)
	token := strings.TrimSpace(string(data))
	if err != nil || !tokenShape.MatchString(token) {
		return errTokenInvalid
	}
	if err := i.privateDirs(); err != nil {
		return err
	}
	if err := writeAtomic(i.dir, "cloudflare.token", []byte(token)); err != nil {
		return err
	}
	setting := dnsSetting{ZoneID: zone, InstalledAt: stamp(i.clock())}
	encoded, err := json.Marshal(setting)
	if err != nil {
		return err
	}
	if err := writeAtomic(i.dir, "dns.json", encoded); err != nil {
		return err
	}
	i.mu.Lock()
	i.dns = &setting
	// A new token is the owner's repair: it is tried at once, the backoff kept for a further failure.
	if i.state.NextTry != "" {
		i.state.NextTry = ""
		i.saveStateLocked()
	}
	i.mu.Unlock()
	i.wake()
	return nil
}

// removeToken removes the token and dns.json, which turns issuance off.
func (i *issuer) removeToken() error {
	for _, name := range []string{"dns.json", "cloudflare.token"} {
		if err := os.Remove(filepath.Join(i.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	i.mu.Lock()
	i.dns = nil
	i.mu.Unlock()
	return nil
}

// readToken reads the installed token at each use, refusing a file anyone else can read.
func (i *issuer) readToken() (string, error) {
	data, err := readPrivate(i.tokenPath(), maxSmallBytes)
	if err != nil {
		if errors.Is(err, errNotOwnerOnly) {
			return "", errors.New("the token file is readable by another account")
		}
		return "", errors.New("the token file could not be read")
	}
	token := strings.TrimSpace(string(data))
	if !tokenShape.MatchString(token) {
		return "", errors.New("the token file does not hold a token")
	}
	return token, nil
}

// client is the DNS client for the current setting, or the token step's failure.
func (i *issuer) dnsClient() (*dnsClient, error) {
	i.mu.Lock()
	name, setting := i.name, i.dns
	i.mu.Unlock()
	if setting == nil {
		return nil, errors.New("no token is installed")
	}
	token, err := i.readToken()
	if err != nil {
		return nil, err
	}
	return &dnsClient{base: i.dnsBase, zone: setting.ZoneID, host: name, token: token, client: i.client}, nil
}

// loop runs the schedule until ctx ends: a reconciliation first, then each due issuance and
// cleanup, waiting on the injected clock between them.
func (i *issuer) loop(ctx context.Context) {
	i.reconcileAll(ctx)
	for ctx.Err() == nil {
		next := i.runDue(ctx)
		var wake <-chan time.Time
		if !next.IsZero() {
			wake = i.after(min(max(next.Sub(i.clock()), minimumWait), maximumWait))
		}
		select {
		case <-ctx.Done():
		case <-i.kick:
		case <-wake:
		}
	}
}

// runDue runs the cleanups and the issuance that are due now and returns when the next is due,
// zero when nothing is scheduled.
func (i *issuer) runDue(ctx context.Context) time.Time {
	// The notices follow the name as it is now.
	i.refreshPending(ctx)
	i.cleanupDue(ctx)
	i.recheckForeign(ctx)
	i.dropCoveredFailure()
	now := i.clock()
	i.mu.Lock()
	due, ok := i.dueLocked(now)
	i.mu.Unlock()
	if ok && !now.Before(due) {
		i.issue(ctx)
	}
	return i.nextWake()
}

func (i *issuer) nextWake() time.Time {
	now := i.clock()
	i.mu.Lock()
	next, ok := i.dueLocked(now)
	if !ok {
		next = time.Time{}
	}
	if check := i.foreignCheck; !check.IsZero() && (next.IsZero() || check.Before(next)) {
		next = check
	}
	i.mu.Unlock()
	open, err := i.store.OpenChallengeIntents(context.Background())
	if err != nil {
		return next
	}
	for _, in := range open {
		if i.stranded(in) {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, in.NextCleanupAt)
		if held := i.heldUntil(in.ID); held.After(t) {
			t, err = held, nil
		}
		if err == nil && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	return next
}

// heldUntil is the in-memory time before which an intent's cleanup is not tried again.
func (i *issuer) heldUntil(id string) time.Time {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cleanupHold[id]
}

// issue runs one issuance and records its success or its failure.
func (i *issuer) issue(ctx context.Context) {
	i.mu.Lock()
	if i.issuing || !i.enabledLocked() {
		i.mu.Unlock()
		return
	}
	i.issuing = true
	name, zone := i.name, i.dns.ZoneID
	i.mu.Unlock()
	defer func() {
		i.mu.Lock()
		i.issuing = false
		i.mu.Unlock()
	}()
	stop := ctx
	ctx, cancel := i.withTimeout(ctx, i.issueTimeout)
	defer cancel()
	if err := i.at("issuance-started"); err != nil {
		return
	}
	step, err := i.obtain(stop, ctx, name, zone)
	if errors.Is(err, errStopped) || (err != nil && ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return
	}
	now := i.clock()
	i.mu.Lock()
	defer i.mu.Unlock()
	// A failure of a setting since replaced is not the new setting's: the next pass judges that.
	if err != nil && (errors.Is(err, errSettingChanged) || i.dns == nil || i.name != name || i.dns.ZoneID != zone) {
		i.logf("the setting changed during an issuance; it starts again with the new one")
		defer i.wake()
		return
	}
	if err != nil {
		backoff := failureFirst
		if i.state.BackoffSeconds > 0 {
			backoff = min(2*time.Duration(i.state.BackoffSeconds)*time.Second, failureMax)
		}
		i.state.LastFailure = &acmeFailure{At: stamp(now), Step: step, Message: stepMessages[step]}
		i.state.BackoffSeconds = int64(backoff / time.Second)
		i.state.NextTry = stamp(now.Add(backoff))
		i.logf("failed at step %s: %v; next try at %s", step, err, shown(now.Add(backoff)))
	} else {
		i.state = acmeState{LastSuccess: stamp(now)}
		i.logf("a certificate for %s was issued and installed", name)
	}
	i.saveStateLocked()
}

// obtain is one issuance: the failed step and its error, or "" and nil once the pair is installed.
// stop is the loop's context, which a shutdown cancels; ctx also carries the issuance's deadline.
func (i *issuer) obtain(stop, ctx context.Context, name, zone string) (string, error) {
	c, err := i.dnsClient()
	if err != nil {
		return "token", err
	}
	if c.zone != zone || c.host != name {
		return "", errSettingChanged
	}
	key, err := i.accountKey()
	if err != nil {
		return "account", err
	}
	ac := &acme.Client{Key: key, DirectoryURL: i.directory, HTTPClient: i.client, UserAgent: "adad"}
	if _, err := ac.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return "account", err
	}
	order, err := ac.AuthorizeOrder(ctx, acme.DomainIDs(name))
	if err != nil {
		return "order", err
	}
	for _, authzURL := range order.AuthzURLs {
		z, err := ac.GetAuthorization(ctx, authzURL)
		if err != nil {
			return "order", err
		}
		if z.Status == acme.StatusValid {
			continue
		}
		var chal *acme.Challenge
		for _, ch := range z.Challenges {
			if ch.Type == "dns-01" {
				chal = ch
			}
		}
		if chal == nil {
			return "order", errors.New("the authorization offers no dns-01 challenge")
		}
		if step, err := i.challenge(stop, ctx, ac, c, order.URI, authzURL, chal); err != nil {
			return step, err
		}
	}
	order, err = ac.WaitOrder(ctx, order.URI)
	if err != nil {
		return "finalize", err
	}
	certKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "finalize", err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{name}}, certKey)
	if err != nil {
		return "finalize", err
	}
	chain, _, err := ac.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return "finalize", err
	}
	var certPEM []byte
	for _, der := range chain {
		certPEM = append(certPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(certKey)
	if err != nil {
		return "install", err
	}
	if err := i.install(certPEM, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})); err != nil {
		return "install", err
	}
	return "", nil
}

// challenge answers one dns-01 challenge: the intent recorded before the record is created, the
// record deleted after the validation whatever its outcome.
func (i *issuer) challenge(stop, ctx context.Context, ac *acme.Client, c *dnsClient, orderURL, authzURL string, chal *acme.Challenge) (string, error) {
	value, err := ac.DNS01ChallengeRecord(chal.Token)
	if err != nil {
		return "dns_create", err
	}
	open, err := i.store.OpenChallengeIntents(ctx)
	if err != nil {
		return "dns_create", err
	}
	i.reconcile(ctx, c, open, true)
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "dns_create", err
	}
	in := store.ChallengeIntent{ID: hex.EncodeToString(raw), Host: c.host, ZoneID: c.zone, RecordName: c.recordName(), TXTValue: value, OrderURL: orderURL}
	if err := i.store.OpenChallengeIntent(ctx, in, i.clock()); err != nil {
		return "dns_create", err
	}
	id, err := c.create(ctx, in.RecordName, value)
	if err != nil {
		// The call may have taken effect all the same: cleanup goes by value.
		i.cleanupAfter(stop, ctx, c, in)
		return "dns_create", err
	}
	if err := i.at("record-created"); err != nil {
		return "dns_create", err
	}
	if err := i.store.SetChallengeRecord(ctx, in.ID, id); err != nil {
		i.logf("the challenge record's id could not be recorded: %v", err)
	} else {
		in.RecordID = id
	}
	defer i.cleanupAfter(stop, ctx, c, in)
	if err := i.propagate(ctx, in.RecordName, value); err != nil {
		return "propagation", err
	}
	if _, err := ac.Accept(ctx, chal); err != nil {
		return "validation", err
	}
	if _, err := ac.WaitAuthorization(ctx, authzURL); err != nil {
		return "validation", err
	}
	return "", nil
}

// propagate waits until public DNS answers the record's value, bounded by the propagation timeout.
func (i *issuer) propagate(ctx context.Context, name, value string) error {
	deadline := i.clock().Add(i.propagationTimeout)
	for {
		lookup, cancel := context.WithTimeout(ctx, 10*time.Second)
		values, err := i.lookupTXT(lookup, name)
		cancel()
		if err == nil && slices.Contains(values, value) {
			return nil
		}
		if !i.clock().Before(deadline) {
			return fmt.Errorf("the record did not appear within %s", i.propagationTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-i.after(i.propagationPoll):
		}
	}
}

// cleanup deletes an intent's record, by its id when it has one, else by its value, and closes
// the intent once the deletion is confirmed; otherwise its cleanup is retried later.
func (i *issuer) cleanup(ctx context.Context, c *dnsClient, in store.ChallengeIntent) {
	if !c.owns(in) {
		i.refreshPending(context.WithoutCancel(ctx))
		return
	}
	// The provider's calls end with ctx; the store still records what they did.
	ctx, cancel := context.WithTimeout(ctx, i.cleanupTimeout)
	defer cancel()
	record := context.WithoutCancel(ctx)
	if in.RecordID != "" {
		err := c.remove(ctx, in.RecordName, in.RecordID)
		if err == nil {
			if err := i.store.CloseChallengeIntent(record, in.ID, i.clock()); err != nil {
				i.logf("closing a challenge intent: %v", err)
			}
			i.refreshPending(record)
			return
		}
		i.logf("deleting the challenge record: %v", err)
	}
	i.reconcile(ctx, c, []store.ChallengeIntent{in}, false)
}

// dropCoveredFailure forgets a failure a valid pair, installed since, has made moot; the backoff
// level stays for the next failure.
func (i *issuer) dropCoveredFailure() {
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, covered := i.coveredLocked(i.clock()); covered && i.state.LastFailure != nil {
		i.state.LastFailure, i.state.NextTry = nil, ""
		i.saveStateLocked()
	}
}

// cleanupAfter is a challenge's own cleanup: an issuance that ran out of time still deletes its
// record at once, with a time of its own, which a shutdown (stop) still cuts short.
func (i *issuer) cleanupAfter(stop, ctx context.Context, c *dnsClient, in store.ChallengeIntent) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		detached, cancel := context.WithCancel(context.WithoutCancel(ctx))
		defer cancel()
		defer context.AfterFunc(stop, cancel)()
		ctx = detached
	}
	i.cleanup(ctx, c, in)
}

// cleanupDue retries the cleanups whose time has come.
func (i *issuer) cleanupDue(ctx context.Context) {
	open, err := i.store.OpenChallengeIntents(ctx)
	if err != nil {
		i.logf("reading the challenge intents: %v", err)
		return
	}
	now := i.clock()
	due := []store.ChallengeIntent{}
	for _, in := range open {
		if i.stranded(in) || now.Before(i.heldUntil(in.ID)) {
			continue
		}
		// One never tried, such as a host's that came back, is due at once.
		if t, err := time.Parse(time.RFC3339Nano, in.NextCleanupAt); in.NextCleanupAt == "" || err == nil && !now.Before(t) {
			due = append(due, in)
		}
	}
	if len(due) == 0 {
		return
	}
	i.mu.Lock()
	if i.cleanupHold == nil {
		i.cleanupHold, i.cleanupTries = map[string]time.Time{}, map[string]int{}
	}
	for _, in := range due {
		tries := max(in.CleanupAttempts, i.cleanupTries[in.ID])
		i.cleanupTries[in.ID] = tries + 1
		i.cleanupHold[in.ID] = now.Add(cleanupBackoff(tries))
	}
	i.mu.Unlock()
	c, err := i.dnsClient()
	if err != nil {
		i.logf("challenge cleanup: %v", err)
		for _, in := range due {
			if !i.stranded(in) {
				i.deferCleanup(ctx, in)
			}
		}
		i.refreshPending(ctx)
		return
	}
	for _, in := range due {
		// What is left stays open, for the next start's reconciliation.
		if ctx.Err() != nil {
			return
		}
		i.cleanup(ctx, c, in)
	}
}

// stranded reports whether an intent's record is not the current host's challenge record: the
// client may not touch it, so nothing is tried until that host name comes back.
func (i *issuer) stranded(in store.ChallengeIntent) bool { return i.strandedBy(in) != "" }

// strandedBy is why an intent cannot be cleaned now: "host" when its record is another host
// name's, "zone" when it was made in another zone than the installed one, else "".
func (i *issuer) strandedBy(in store.ChallengeIntent) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	if in.RecordName != "_acme-challenge."+i.name {
		return "host"
	}
	if i.dns != nil && in.ZoneID != i.dns.ZoneID {
		return "zone"
	}
	return ""
}

// owns reports whether the client is for the intent's own record and zone.
func (c *dnsClient) owns(in store.ChallengeIntent) bool {
	return in.RecordName == c.recordName() && in.ZoneID == c.zone
}

// reconcileAll is the start's reconciliation of every open intent.
func (i *issuer) reconcileAll(ctx context.Context) {
	open, err := i.store.OpenChallengeIntents(ctx)
	if err != nil {
		i.logf("reading the challenge intents: %v", err)
		return
	}
	i.refreshPending(ctx)
	c, err := i.dnsClient()
	if err != nil {
		if len(open) == 0 {
			return
		}
		// On the cleanup timer, so they are tried again without a restart.
		i.logf("challenge reconciliation: %v", err)
		for _, in := range open {
			if in.NextCleanupAt == "" && !i.stranded(in) {
				i.deferCleanup(ctx, in)
			}
		}
		i.refreshPending(ctx)
		return
	}
	// The challenge name is listed even with no intent open, so a foreign record is noticed.
	i.reconcile(ctx, c, open, true)
}

// recheckForeign lists the challenge name again while a foreign record is noted, so the notice
// clears once the owner removes it; nothing is deleted that no intent holds.
func (i *issuer) recheckForeign(ctx context.Context) {
	i.mu.Lock()
	due := !i.foreignCheck.IsZero() && !i.clock().Before(i.foreignCheck)
	if due {
		// Moved on before the listing, so a failing provider is asked again only an hour later.
		i.foreignCheck = i.clock().Add(foreignRecheck)
	}
	i.mu.Unlock()
	if !due {
		return
	}
	c, err := i.dnsClient()
	if err != nil {
		return
	}
	i.reconcile(ctx, c, nil, true)
}

// reconcile lists the challenge name of each intent given (and the client's own when always is
// set) and deletes the records whose value an open intent holds, and no others. Each intent given
// closes once no record holds its value, or has its cleanup deferred.
func (i *issuer) reconcile(ctx context.Context, c *dnsClient, intents []store.ChallengeIntent, always bool) {
	record := context.WithoutCancel(ctx)
	defer i.refreshPending(record)
	open, err := i.store.OpenChallengeIntents(record)
	if err != nil {
		i.logf("reading the challenge intents: %v", err)
		return
	}
	own := []store.ChallengeIntent{}
	for _, in := range intents {
		if c.owns(in) {
			own = append(own, in)
		}
	}
	intents = own
	held := map[string]bool{}
	for _, in := range open {
		held[in.TXTValue] = true
	}
	names := []string{}
	if always {
		names = append(names, c.recordName())
	}
	for _, in := range intents {
		if !slices.Contains(names, in.RecordName) {
			names = append(names, in.RecordName)
		}
	}
	for _, name := range names {
		records, err := c.list(ctx, name)
		failed := map[string]bool{}
		if err != nil {
			i.logf("listing the challenge records: %v", err)
		} else {
			foreign := 0
			for _, r := range records {
				if !held[r.Value] {
					foreign++
					continue
				}
				if err := c.remove(ctx, name, r.ID); err != nil {
					i.logf("deleting a challenge record: %v", err)
					failed[r.Value] = true
				}
			}
			i.setForeign(name, foreign)
		}
		for _, in := range intents {
			if in.RecordName != name {
				continue
			}
			if err != nil || failed[in.TXTValue] {
				// Cut short by a stop rather than refused: left for the next start, not counted.
				if !errors.Is(ctx.Err(), context.Canceled) {
					i.deferCleanup(record, in)
				}
				continue
			}
			if err := i.store.CloseChallengeIntent(record, in.ID, i.clock()); err != nil && !errors.Is(err, store.ErrNotFound) {
				i.logf("closing a challenge intent: %v", err)
			}
		}
	}
}

func (i *issuer) deferCleanup(ctx context.Context, in store.ChallengeIntent) {
	next := i.clock().Add(cleanupBackoff(in.CleanupAttempts))
	if err := i.store.DeferChallengeCleanup(ctx, in.ID, next); err != nil && !errors.Is(err, store.ErrNotFound) {
		i.logf("deferring a challenge cleanup: %v", err)
		return
	}
	// Recorded: the store's count is the authority again.
	i.mu.Lock()
	delete(i.cleanupTries, in.ID)
	i.mu.Unlock()
}

// setForeign keeps the notice of records at the challenge name that no intent holds.
func (i *issuer) setForeign(name string, count int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if count == 0 {
		i.foreign, i.foreignCheck = nil, time.Time{}
		return
	}
	i.foreignCheck = i.clock().Add(foreignRecheck)
	if i.foreign == nil {
		now := i.clock()
		i.foreign = &api.Notice{ID: "foreign_record-" + noticeID(stamp(now)), Kind: "foreign_record", At: shown(now), Step: "cleanup"}
	}
	i.foreign.Message = fmt.Sprintf("%d TXT record(s) at %s that adad did not create are left in place; remove them at the DNS provider if they are no longer needed.", count, name)
}

// refreshPending keeps the notice of intents still open after a failed cleanup.
func (i *issuer) refreshPending(ctx context.Context) {
	open, err := i.store.OpenChallengeIntents(ctx)
	if err != nil {
		return
	}
	var first, next time.Time
	count := 0
	others, earlier := []string{}, []string{}
	for _, in := range open {
		if why := i.strandedBy(in); why != "" {
			list := &others
			if why == "zone" {
				list = &earlier
			}
			if !slices.Contains(*list, in.RecordName) {
				*list = append(*list, in.RecordName)
			}
			created, _ := time.Parse(time.RFC3339Nano, in.CreatedAt)
			if first.IsZero() || created.Before(first) {
				first = created
			}
			continue
		}
		if in.CleanupAttempts == 0 {
			continue
		}
		count++
		created, _ := time.Parse(time.RFC3339Nano, in.CreatedAt)
		if first.IsZero() || created.Before(first) {
			first = created
		}
		if t, err := time.Parse(time.RFC3339Nano, in.NextCleanupAt); err == nil && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if count == 0 && len(others) == 0 && len(earlier) == 0 {
		i.pending = nil
		return
	}
	parts := []string{}
	if count > 0 {
		parts = append(parts, fmt.Sprintf("%d challenge record(s) could not be deleted yet; adad keeps trying.", count))
	}
	if len(others) > 0 {
		parts = append(parts, fmt.Sprintf("The TXT record(s) at %s belong to a host name this listener no longer has; delete them at the DNS provider. adad closes them by itself if that host name comes back.", strings.Join(others, ", ")))
	}
	if len(earlier) > 0 {
		parts = append(parts, fmt.Sprintf("The TXT record(s) at %s are in an earlier zone than the one now installed; delete them there at the DNS provider. adad closes them by itself if that zone comes back.", strings.Join(earlier, ", ")))
	}
	n := &api.Notice{ID: "cleanup_pending-" + noticeID(stamp(first)), Kind: "cleanup_pending", At: shown(first), Step: "cleanup", Message: strings.Join(parts, " ")}
	if !next.IsZero() {
		n.NextRetry = shown(next)
	}
	i.pending = n
}

// accountKey is the ACME account's P-256 key, made once and kept owner-only.
func (i *issuer) accountKey() (*ecdsa.PrivateKey, error) {
	path := filepath.Join(i.dir, "account.key")
	data, err := readPrivate(path, maxPEMBytes)
	if errors.Is(err, fs.ErrNotExist) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, err
		}
		if err := i.privateDirs(); err != nil {
			return nil, err
		}
		if err := writeAtomic(i.dir, "account.key", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})); err != nil {
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, errors.New("the account key could not be read; it must be readable by this account alone")
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "EC PRIVATE KEY" {
		return nil, errors.New("the account key is not a PEM EC key")
	}
	key, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil || key.Curve != elliptic.P256() {
		return nil, errors.New("the account key is not a P-256 key")
	}
	return key, nil
}
