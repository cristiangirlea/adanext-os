package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cristiangirlea/ada-os/internal/api"
	"github.com/cristiangirlea/ada-os/internal/store"
)

var bg = context.Background()

func TestIssuanceAgainstAFakeACMEServerInstallsAPairTheListenerServes(t *testing.T) {
	f := newACMEFixture(t)
	if s := f.l.Status(); s.State != "off" || s.Issuance.State != "off" || s.Issuance.Enabled {
		t.Fatalf("before the token: %+v", s)
	}
	status := f.installToken(t)
	if !status.Issuance.Enabled || status.Issuance.ZoneID != f.dns.zone || status.Issuance.TokenInstalledAt != testNow.Format(time.RFC3339) {
		t.Fatalf("after the token: %+v", status.Issuance)
	}
	// No valid pair: the first issuance is due at once.
	f.i.runDue(bg)
	if f.acme.orderCount() != 1 {
		t.Fatalf("%d orders", f.acme.orderCount())
	}
	s := f.l.Status()
	if s.State != "serving" || s.Certificate == nil || s.Issuance.State != "idle" || s.Issuance.LastSuccess != testNow.Format(time.RFC3339) {
		t.Fatalf("after issuance: %+v %+v", s, s.Issuance)
	}
	// A 90-day certificate is renewed 30 days before it expires, 60 days in.
	if s.Issuance.NextRenewal != testNow.Add(60*24*time.Hour).Format(time.RFC3339) {
		t.Fatalf("next renewal %s", s.Issuance.NextRenewal)
	}
	got, err := handshake(t, f.address, f.ca)
	if err != nil || got != s.Certificate.SHA256 {
		t.Fatalf("served %s, %v; installed %s", got, err, s.Certificate.SHA256)
	}
	if len(f.dns.values(f.dns.name())) != 0 || len(f.openIntents(t)) != 0 {
		t.Fatalf("left behind: records %v, intents %+v", f.dns.values(f.dns.name()), f.openIntents(t))
	}
	if len(s.Issuance.Notices) != 0 {
		t.Fatalf("notices %+v", s.Issuance.Notices)
	}
	// The account key is made once: a second issuance registers the same key, with a fresh certificate key.
	f.clock.Advance(60 * 24 * time.Hour)
	f.i.runDue(bg)
	f.acme.mu.Lock()
	accounts, keys := f.acme.accounts, f.acme.certKeys
	f.acme.mu.Unlock()
	if f.acme.orderCount() != 2 || len(accounts) != 2 || accounts[0] != accounts[1] || len(keys) != 2 || string(keys[0]) == string(keys[1]) {
		t.Fatalf("orders %d, accounts %v, %d certificate keys", f.acme.orderCount(), accounts, len(keys))
	}
	if _, err := readPrivate(filepath.Join(f.dir, "acme", "account.key"), maxPEMBytes); err != nil {
		t.Fatalf("the account key is not owner-only: %v", err)
	}
}

func TestRenewalIsDueThirtyDaysBeforeExpiryOrAtHalfTheLifetimeWhicheverIsFirst(t *testing.T) {
	for _, c := range []struct {
		lifetime, due time.Duration
	}{{90 * 24 * time.Hour, 60 * 24 * time.Hour}, {200 * 24 * time.Hour, 170 * 24 * time.Hour}, {60 * 24 * time.Hour, 30 * 24 * time.Hour}, {59 * 24 * time.Hour, 29 * 24 * time.Hour}, {45 * 24 * time.Hour, 15 * 24 * time.Hour}, {6 * 24 * time.Hour, 3 * 24 * time.Hour}} {
		f := newACMEFixture(t)
		f.acme.lifetime = c.lifetime
		f.installToken(t)
		f.i.runDue(bg)
		if f.acme.orderCount() != 1 {
			t.Fatalf("%s: the first issuance did not run", c.lifetime)
		}
		f.clock.Advance(c.due - time.Second)
		if next := f.i.runDue(bg); f.acme.orderCount() != 1 || !next.Equal(testNow.Add(c.due)) {
			t.Fatalf("%s: renewed before it was due, or next %s", c.lifetime, next)
		}
		f.clock.Advance(time.Second)
		f.i.runDue(bg)
		if f.acme.orderCount() != 2 {
			t.Fatalf("%s: not renewed when due", c.lifetime)
		}
	}
}

func TestAFailureRetriesAfterOneTwoFourEightSixteenThenTwentyFourHoursAndARestartKeepsIt(t *testing.T) {
	f := newACMEFixture(t)
	f.acme.set(func(a *fakeACME) { a.failOrder = true })
	f.installToken(t)
	f.i.runDue(bg)
	tries := 1
	for _, wait := range []time.Duration{1, 2, 4, 8, 16, 24, 24} {
		wait *= time.Hour
		failed := f.notices("renewal_failed")
		if len(failed) != 1 || failed[0].Step != "order" || failed[0].NextRetry != f.clock.Now().Add(wait).Format(time.RFC3339) || failed[0].At != f.clock.Now().Format(time.RFC3339) {
			t.Fatalf("after try %d: %+v", tries, f.l.Status().Issuance)
		}
		if f.l.Status().Issuance.State != "failed" {
			t.Fatalf("state %s", f.l.Status().Issuance.State)
		}
		f.clock.Advance(wait - time.Second)
		f.i.runDue(bg)
		if n := countTries(f); n != tries {
			t.Fatalf("%d tries during the backoff, want %d", n, tries)
		}
		if tries == 7 {
			// A restart keeps the backoff and the notice.
			f.restart(t)
			if failed := f.notices("renewal_failed"); len(failed) != 1 || failed[0].NextRetry != f.clock.Now().Add(time.Second).Format(time.RFC3339) {
				t.Fatalf("after the restart: %+v", f.l.Status().Issuance)
			}
			f.i.runDue(bg)
			if n := countTries(f); n != tries {
				t.Fatal("the restart tried at once")
			}
		}
		f.clock.Advance(time.Second)
		f.i.runDue(bg)
		tries++
		if n := countTries(f); n != tries {
			t.Fatalf("%d tries after %s, want %d", n, wait, tries)
		}
	}
	f.acme.set(func(a *fakeACME) { a.failOrder = false })
	f.clock.Advance(24 * time.Hour)
	f.i.runDue(bg)
	if s := f.l.Status(); s.State != "serving" || len(s.Issuance.Notices) != 0 || s.Issuance.State != "idle" {
		t.Fatalf("after a success: %+v", s)
	}
	data, err := readPrivate(filepath.Join(f.dir, "acme", "state.json"), maxSmallBytes)
	if err != nil || strings.Contains(string(data), "order") {
		t.Fatalf("state.json %s, %v", data, err)
	}
}

// countTries is how many issuances reached the certificate authority: each registers its account.
func countTries(f *acmeFixture) int {
	f.acme.mu.Lock()
	defer f.acme.mu.Unlock()
	return len(f.acme.accounts)
}

func TestEachFailureIsNoticedWhenItHappensAndExpiryIsWarnedFromFourteenDaysBefore(t *testing.T) {
	f := newACMEFixture(t)
	f.acme.lifetime = 100 * 24 * time.Hour
	f.installToken(t)
	f.i.runDue(bg)
	// 30 days before expiry: renewal is due at 70, the certificate expires at 100.
	f.acme.set(func(a *fakeACME) { a.failValidation = true })
	f.clock.Advance(70 * 24 * time.Hour)
	f.i.runDue(bg)
	if failed := f.notices("renewal_failed"); len(failed) != 1 || failed[0].Step != "validation" || failed[0].Message == "" {
		t.Fatalf("a failure 30 days before expiry: %+v", f.l.Status().Issuance.Notices)
	}
	if w := f.notices("expiry_warning"); len(w) != 0 {
		t.Fatalf("a warning 30 days before expiry: %+v", w)
	}
	f.clock.Advance(16*24*time.Hour - time.Second)
	if w := f.notices("expiry_warning"); len(w) != 0 {
		t.Fatalf("a warning more than 14 days before expiry: %+v", w)
	}
	f.clock.Advance(time.Second)
	w := f.notices("expiry_warning")
	if len(w) != 1 || w[0].At != testNow.Add(86*24*time.Hour).Format(time.RFC3339) || !strings.Contains(w[0].Message, testNow.Add(100*24*time.Hour).Format("2006-01-02")) {
		t.Fatalf("14 days before expiry: %+v", w)
	}
	f.acme.set(func(a *fakeACME) { a.failValidation = false })
	f.clock.Advance(24 * time.Hour)
	f.i.runDue(bg)
	if n := f.l.Status().Issuance.Notices; len(n) != 0 {
		t.Fatalf("after the renewal: %+v", n)
	}
}

func TestTheExpiryWarningHoldsWithoutAnyFailure(t *testing.T) {
	f := newACMEFixture(t)
	// A pair installed from files, renewal not yet possible: no token.
	cert, key := f.ca.pair(t, testNow.Add(-time.Hour), testNow.Add(20*24*time.Hour), testHost)
	if _, err := f.l.InstallCertificate(bg, chosen(t, cert), chosen(t, key)); err != nil {
		t.Fatal(err)
	}
	if w := f.notices("expiry_warning"); len(w) != 0 {
		t.Fatalf("20 days before expiry: %+v", w)
	}
	f.clock.Advance(6 * 24 * time.Hour)
	if w := f.notices("expiry_warning"); len(w) != 1 || len(f.notices("renewal_failed")) != 0 {
		t.Fatalf("14 days before expiry: %+v", f.l.Status().Issuance.Notices)
	}
}

func TestTheChallengeRecordIsDeletedAfterASuccessAndAfterAFailedValidation(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.acme.set(func(a *fakeACME) { a.failValidation = true })
	f.i.runDue(bg)
	if len(f.notices("renewal_failed")) != 1 || len(f.dns.values(f.dns.name())) != 0 || len(f.openIntents(t)) != 0 {
		t.Fatalf("after a failed validation: records %v, intents %+v, notices %+v", f.dns.values(f.dns.name()), f.openIntents(t), f.l.Status().Issuance.Notices)
	}
	f.acme.set(func(a *fakeACME) { a.failValidation = false })
	f.clock.Advance(time.Hour)
	f.i.runDue(bg)
	if f.l.Status().State != "serving" || len(f.dns.values(f.dns.name())) != 0 || len(f.openIntents(t)) != 0 {
		t.Fatalf("after a success: records %v, intents %+v", f.dns.values(f.dns.name()), f.openIntents(t))
	}
	var closed int
	f.dns.mu.Lock()
	calls := append([]string{}, f.dns.calls...)
	f.dns.mu.Unlock()
	for _, c := range calls {
		if strings.HasPrefix(c, "DELETE ") {
			closed++
		}
	}
	if closed != 2 {
		t.Fatalf("calls %v", calls)
	}
}

// leftover records an open intent and its record as a coordinator that stopped would leave them.
func leftover(t *testing.T, f *acmeFixture, id, value string, withRecordID bool) {
	t.Helper()
	recordID := f.dns.add(value)
	if err := f.store.OpenChallengeIntent(bg, store.ChallengeIntent{ID: id, Host: testHost, ZoneID: f.dns.zone, RecordName: f.dns.name(), TXTValue: value, OrderURL: f.acme.srv.URL + "/order/9"}, testNow.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if withRecordID {
		if err := f.store.SetChallengeRecord(bg, id, recordID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestARestartDeletesALeftoverRecordByItsValue(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	leftover(t, f, "with-id", "value-with-id", true)
	leftover(t, f, "without-id", "value-without-id", false)
	f.restart(t)
	f.i.reconcileAll(bg)
	if v := f.dns.values(f.dns.name()); len(v) != 0 {
		t.Fatalf("records left: %v", v)
	}
	if open := f.openIntents(t); len(open) != 0 {
		t.Fatalf("intents left open: %+v", open)
	}
}

func TestACrashBetweenTheCreateCallAndRecordingTheIDIsCleanedByValueAtTheRestart(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.i.step = func(step string) error {
		if step == "record-created" {
			return errStopped
		}
		return nil
	}
	f.i.runDue(bg)
	open := f.openIntents(t)
	if len(open) != 1 || open[0].RecordID != "" || len(f.dns.values(f.dns.name())) != 1 || f.dns.values(f.dns.name())[0] != open[0].TXTValue {
		t.Fatalf("after the crash: intents %+v, records %v", open, f.dns.values(f.dns.name()))
	}
	f.restart(t)
	f.i.reconcileAll(bg)
	if v := f.dns.values(f.dns.name()); len(v) != 0 || len(f.openIntents(t)) != 0 {
		t.Fatalf("after the restart: records %v, intents %+v", v, f.openIntents(t))
	}
}

func TestAFailedCleanupKeepsTheIntentOpenAndRetriesOnItsOwnTimerUntilTheDeletionIsConfirmed(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.dns.set(func(d *fakeDNS) { d.failDelete = true })
	// The listing works for the reconciliation before the challenge, then fails with the deletion.
	f.i.step = func(step string) error {
		if step == "record-created" {
			f.dns.set(func(d *fakeDNS) { d.failList = true })
		}
		return nil
	}
	next := f.i.runDue(bg)
	f.i.step = nil
	if f.l.Status().State != "serving" {
		t.Fatalf("the issuance did not succeed: %+v", f.l.Status())
	}
	open := f.openIntents(t)
	if len(open) != 1 || open[0].CleanupAttempts != 1 || open[0].NextCleanupAt != testNow.Add(time.Minute).Format(time.RFC3339Nano) {
		t.Fatalf("intents %+v", open)
	}
	if !next.Equal(testNow.Add(time.Minute)) {
		t.Fatalf("the next wake is %s, not the cleanup's", next)
	}
	if p := f.notices("cleanup_pending"); len(p) != 1 || p[0].Step != "cleanup" || p[0].NextRetry != testNow.Add(time.Minute).Format(time.RFC3339) {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	// Doubling from 1 minute: 1, 2, 4 ... while it fails, with no issuance due.
	wait, retries := time.Minute, 0
	for range 3 {
		f.clock.Advance(wait - time.Second)
		before := f.dns.callCount()
		f.i.runDue(bg)
		if f.dns.callCount() != before {
			t.Fatal("cleanup retried before its time")
		}
		f.clock.Advance(time.Second)
		next = f.i.runDue(bg)
		retries++
		wait *= 2
		if f.dns.callCount() == before || !next.Equal(f.clock.Now().Add(wait)) || f.openIntents(t)[0].CleanupAttempts != 1+retries {
			t.Fatalf("after retry %d: next %s, intents %+v", retries, next, f.openIntents(t))
		}
	}
	if f.acme.orderCount() != 1 {
		t.Fatalf("%d orders: cleanup waited for or stood in for an issuance", f.acme.orderCount())
	}
	if len(f.openIntents(t)) != 1 || len(f.dns.values(f.dns.name())) != 1 {
		t.Fatal("closed without a confirmed deletion")
	}
	f.dns.set(func(d *fakeDNS) { d.failList, d.failDelete = false, false })
	f.clock.Advance(wait)
	f.i.runDue(bg)
	if len(f.openIntents(t)) != 0 || len(f.dns.values(f.dns.name())) != 0 || len(f.notices("cleanup_pending")) != 0 {
		t.Fatalf("after the deletion: intents %+v, records %v", f.openIntents(t), f.dns.values(f.dns.name()))
	}
}

func TestCleanupBackoffDoublesFromAMinuteToAnHour(t *testing.T) {
	want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60}
	for attempts, w := range want {
		if got := cleanupBackoff(attempts); got != w*time.Minute {
			t.Fatalf("after %d failures: %s", attempts, got)
		}
	}
}

func TestATXTRecordWhoseValueNoIntentHoldsIsLeftInPlaceWithANotice(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.dns.add("someone-elses-value")
	leftover(t, f, "mine", "my-value", false)
	f.i.reconcileAll(bg)
	if v := f.dns.values(f.dns.name()); len(v) != 1 || v[0] != "someone-elses-value" {
		t.Fatalf("records %v", v)
	}
	if n := f.notices("foreign_record"); len(n) != 1 || n[0].Message == "" {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	// Issuance goes on beside it, and leaves it.
	f.i.runDue(bg)
	if f.l.Status().State != "serving" {
		t.Fatalf("status %+v", f.l.Status())
	}
	if v := f.dns.values(f.dns.name()); len(v) != 1 || v[0] != "someone-elses-value" {
		t.Fatalf("records %v", v)
	}
}

func TestTheDNSClientRefusesAnyOtherNameOrZoneBeforeCalling(t *testing.T) {
	dns := newFakeDNS(t, testHost)
	dns.refuse = true
	c := &dnsClient{base: dns.base(), zone: dns.zone, host: testHost, token: dns.token, client: dns.srv.Client()}
	for _, name := range []string{"_acme-challenge.other.adanext.si", "home.adanext.si", "_acme-challenge.home.adanext.si.", "x._acme-challenge.home.adanext.si"} {
		if _, err := c.list(bg, name); err == nil {
			t.Fatalf("listed %s", name)
		}
		if _, err := c.create(bg, name, "v"); err == nil {
			t.Fatalf("created %s", name)
		}
		if err := c.remove(bg, name, strings.Repeat("a", 32)); err == nil {
			t.Fatalf("deleted at %s", name)
		}
	}
	for _, id := range []string{"", "../../zones", "a/b", "a?b=1", strings.Repeat("a", 65)} {
		if err := c.remove(bg, dns.name(), id); err == nil {
			t.Fatalf("deleted id %q", id)
		}
	}
	other := *c
	other.zone = "../" + strings.Repeat("a", 29)
	if _, err := other.list(bg, dns.name()); err == nil {
		t.Fatal("listed on a malformed zone")
	}
	if dns.callCount() != 0 {
		t.Fatalf("calls %v", dns.calls)
	}
}

func TestTheTokenAppearsInNoLogErrorStatusOrNotice(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.dns.set(func(d *fakeDNS) { d.failCreate, d.echo = true, true })
	f.i.runDue(bg)
	if len(f.notices("renewal_failed")) != 1 || f.notices("renewal_failed")[0].Step != "dns_create" {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	c := &dnsClient{base: f.dns.base(), zone: f.dns.zone, host: testHost, token: f.dns.token, client: f.dns.srv.Client()}
	_, err := c.create(bg, f.dns.name(), "v")
	if err == nil {
		t.Fatal("the failing create succeeded")
	}
	status, _ := json.Marshal(f.l.Status())
	state, _ := os.ReadFile(filepath.Join(f.dir, "acme", "state.json"))
	dnsJSON, _ := os.ReadFile(filepath.Join(f.dir, "acme", "dns.json"))
	for what, text := range map[string]string{"the log": f.log.String(), "the error": err.Error(), "the status": string(status), "state.json": string(state), "dns.json": string(dnsJSON)} {
		if strings.Contains(text, f.dns.token) || strings.Contains(strings.ToLower(text), "bearer") || strings.Contains(strings.ToLower(text), "authorization") {
			t.Fatalf("%s holds the token or its header: %s", what, text)
		}
	}
	if !strings.Contains(f.log.String(), "dns_create") && !strings.Contains(f.log.String(), "challenge record") {
		t.Fatalf("the log does not say what failed: %s", f.log.String())
	}
}

func TestATokenFileReadableByOthersIsRefusedAndNotUsed(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	loosen(t, filepath.Join(f.dir, "acme", "cloudflare.token"))
	f.dns.set(func(d *fakeDNS) { d.refuse = true })
	f.i.runDue(bg)
	refused := f.notices("token_refused")
	if len(refused) != 1 || refused[0].Step != "token" || len(f.notices("renewal_failed")) != 0 || f.l.Status().Issuance.State != "failed" {
		t.Fatalf("notices %+v", f.l.Status().Issuance)
	}
	if f.acme.orderCount() != 0 || f.dns.callCount() != 0 {
		t.Fatal("the refused token was used")
	}
}

func TestADNSTokenFileIsCheckedAndCopiedOwnerOnlyAndRemoved(t *testing.T) {
	f := newACMEFixture(t)
	var refusal *api.ListenerError
	for name, content := range map[string]string{"short": "abc", "long": strings.Repeat("a", 201), "spaces": "abcd efgh ijkl mnop qrst", "quotes": `"` + strings.Repeat("a", 24) + `"`, "two lines": strings.Repeat("a", 24) + "\n" + strings.Repeat("b", 24), "empty": ""} {
		if _, err := f.l.InstallDNSToken(bg, chosen(t, []byte(content)), f.dns.zone); !errors.As(err, &refusal) || refusal.Code != "token_invalid" || content != "" && strings.Contains(refusal.Message, content) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	dir := t.TempDir()
	if _, err := f.l.InstallDNSToken(bg, dir, f.dns.zone); !errors.As(err, &refusal) || refusal.Code != "token_invalid" || strings.Contains(refusal.Message, dir) {
		t.Fatalf("a directory: %v", err)
	}
	if _, err := f.l.InstallDNSToken(bg, filepath.Join(dir, "missing"), f.dns.zone); !errors.As(err, &refusal) || refusal.Code != "token_invalid" {
		t.Fatalf("a missing file: %v", err)
	}
	if _, err := f.l.InstallDNSToken(bg, chosen(t, []byte(f.dns.token)), "NOT-A-ZONE"); !errors.As(err, &refusal) || refusal.Code != "zone_invalid" {
		t.Fatalf("a bad zone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "acme", "cloudflare.token")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused token was written: %v", err)
	}
	status := f.installToken(t)
	data, err := readPrivate(filepath.Join(f.dir, "acme", "cloudflare.token"), maxSmallBytes)
	if err != nil || string(data) != f.dns.token {
		t.Fatalf("the copied token: %v", err)
	}
	if !status.Issuance.Enabled || status.Issuance.ZoneID != f.dns.zone {
		t.Fatalf("status %+v", status.Issuance)
	}
	status, err = f.l.RemoveDNSToken(bg)
	if err != nil || status.Issuance.Enabled || status.Issuance.State != "off" || status.Issuance.ZoneID != "" || status.Issuance.TokenInstalledAt != "" {
		t.Fatalf("after removal: %+v, %v", status.Issuance, err)
	}
	for _, name := range []string{"cloudflare.token", "dns.json"} {
		if _, err := os.Lstat(filepath.Join(f.dir, "acme", name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s left: %v", name, err)
		}
	}
	f.i.runDue(bg)
	if f.acme.orderCount() != 0 {
		t.Fatal("issued without a token")
	}
	// After a restart, a token installed before is found again.
	f.installToken(t)
	f.restart(t)
	if s := f.l.Status().Issuance; !s.Enabled || s.ZoneID != f.dns.zone || s.TokenInstalledAt == "" {
		t.Fatalf("after a restart: %+v", s)
	}
}

func TestIssuanceIsOffUntilTheListenerHasANameAndAnAddress(t *testing.T) {
	f := newACMEFixture(t)
	if _, err := f.l.Configure(bg, api.ListenerSetting{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	f.installToken(t)
	f.i.runDue(bg)
	if s := f.l.Status().Issuance; s.Enabled || s.State != "off" || f.acme.orderCount() != 0 {
		t.Fatalf("without a name: %+v, %d orders", s, f.acme.orderCount())
	}
	if _, err := f.l.Configure(bg, api.ListenerSetting{Enabled: true, Address: f.address, Name: testHost}); err != nil {
		t.Fatal(err)
	}
	f.i.runDue(bg)
	if f.acme.orderCount() != 1 || f.l.Status().State != "serving" {
		t.Fatalf("with both: %d orders, %+v", f.acme.orderCount(), f.l.Status())
	}
}

func TestTheIssuanceLoopRunsOnTheInjectedClock(t *testing.T) {
	f := newACMEFixture(t)
	// Thirty days and four hours: 30 days before expiry is 4 hours in.
	f.acme.lifetime = 30*24*time.Hour + 4*time.Hour
	timers := runLoop(t, f)
	// Every wait is an hour at most, and the loop rereads the clock after each.
	for hour := 1; hour < 4; hour++ {
		armed := timers.armedCount()
		timers.advance(time.Hour)
		waitFor(t, func() bool { return timers.armedCount() > armed })
		if f.acme.orderCount() != 1 {
			t.Fatalf("renewed after %d hours", hour)
		}
	}
	timers.advance(time.Hour)
	waitFor(t, func() bool { return f.acme.orderCount() == 2 })
}

func TestAWallClockJumpPastTheRenewalIsSeenWithinAnHour(t *testing.T) {
	f := newACMEFixture(t)
	timers := runLoop(t, f)
	// A suspended host: the wall clock moves 60 days while no timer counts.
	f.clock.Advance(60 * 24 * time.Hour)
	timers.advance(time.Hour)
	waitFor(t, func() bool { return f.acme.orderCount() == 2 })
}

// runLoop installs the token and runs the issuer's loop on fake timers until the test ends, after its first issuance.
func runLoop(t *testing.T, f *acmeFixture) *fakeTimers {
	t.Helper()
	timers := newFakeTimers(f.clock)
	f.i.after = timers.after
	f.installToken(t)
	// The install's wake would start a second pass after the first issuance, arming a fresh wait
	// after the test's advance; the loop's own first pass issues anyway.
	select {
	case <-f.i.kick:
	default:
	}
	ctx, cancel := context.WithCancel(bg)
	done := make(chan struct{})
	go func() { defer close(done); f.i.loop(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	// Parked after the first issuance: it succeeded and its next wait is armed.
	waitFor(t, func() bool {
		return f.acme.orderCount() == 1 && f.l.Status().Issuance.LastSuccess != "" && timers.waiting() >= 1
	})
	return timers
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestALeftoverIntentTheStartCannotReconcileGoesOnTheCleanupTimer(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	leftover(t, f, "left", "left-value", false)
	loosen(t, filepath.Join(f.dir, "acme", "cloudflare.token"))
	f.restart(t)
	f.i.reconcileAll(bg)
	open := f.openIntents(t)
	if len(open) != 1 || open[0].NextCleanupAt != testNow.Add(time.Minute).Format(time.RFC3339Nano) || len(f.notices("cleanup_pending")) != 1 {
		t.Fatalf("intents %+v, notices %+v", open, f.l.Status().Issuance.Notices)
	}
	// The owner installs the token again; the timer's next pass deletes the record.
	f.installToken(t)
	f.clock.Advance(time.Minute)
	f.i.cleanupDue(bg)
	if len(f.openIntents(t)) != 0 || len(f.dns.values(f.dns.name())) != 0 {
		t.Fatalf("after the retry: intents %+v, records %v", f.openIntents(t), f.dns.values(f.dns.name()))
	}
}

func TestTheDNSClientTreatsARedirectAsAFailureAndDoesNotFollowIt(t *testing.T) {
	dns := newFakeDNS(t, testHost)
	dns.redirect = true
	c := &dnsClient{base: dns.base(), zone: dns.zone, host: testHost, token: dns.token, client: dns.srv.Client()}
	if _, err := c.list(bg, dns.name()); err == nil {
		t.Fatal("a redirected listing succeeded")
	}
	dns.mu.Lock()
	defer dns.mu.Unlock()
	if len(dns.calls) != 1 || dns.redirected != 0 {
		t.Fatalf("calls %v, %d reached the redirect's target", dns.calls, dns.redirected)
	}
}

func TestAnIntentForAnotherHostIsLeftOpenWithoutCallsAndNamedForTheOwner(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	old := "_acme-challenge.old.adanext.si"
	if err := f.store.OpenChallengeIntent(bg, store.ChallengeIntent{ID: "old", Host: "old.adanext.si", ZoneID: f.dns.zone, RecordName: old, TXTValue: "old-value", OrderURL: "o"}, testNow.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	f.i.reconcileAll(bg)
	f.i.runDue(bg)
	if f.l.Status().State != "serving" {
		t.Fatalf("issuance for the current host: %+v", f.l.Status())
	}
	for range 3 {
		f.clock.Advance(2 * time.Hour)
		f.i.runDue(bg)
	}
	open := f.openIntents(t)
	if len(open) != 1 || open[0].ID != "old" || open[0].CleanupAttempts != 0 || open[0].NextCleanupAt != "" {
		t.Fatalf("intents %+v", open)
	}
	pending := f.notices("cleanup_pending")
	if len(pending) != 1 || !strings.Contains(pending[0].Message, old) || pending[0].NextRetry != "" {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	f.dns.mu.Lock()
	defer f.dns.mu.Unlock()
	for _, c := range f.dns.calls {
		if strings.Contains(c, "old.adanext.si") {
			t.Fatalf("a call for the other host: %s", c)
		}
	}
}

func TestASettingChangedAsAnIssuanceStartsRecordsNothingAndTheNextPassUsesTheNewName(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	other := "other.adanext.si"
	f.i.step = func(step string) error {
		if step == "issuance-started" {
			f.i.step = nil
			f.acme.set(func(a *fakeACME) { a.host = other })
			f.dns.set(func(d *fakeDNS) { d.host = other })
			if _, err := f.l.Configure(bg, api.ListenerSetting{Enabled: true, Address: f.address, Name: other}); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	f.i.runDue(bg)
	if s := f.l.Status().Issuance; len(s.Notices) != 0 || s.State == "failed" || countTries(f) != 0 {
		t.Fatalf("after the change: %+v, %d tries", s, countTries(f))
	}
	f.i.runDue(bg)
	if s := f.l.Status(); s.State != "serving" || s.Certificate == nil || len(s.Certificate.Names) != 1 || s.Certificate.Names[0] != other {
		t.Fatalf("the next pass: %+v", s)
	}
}

func TestAFailureNoticeHasNoNextRetryOnceTheTokenIsRemoved(t *testing.T) {
	f := newACMEFixture(t)
	f.acme.set(func(a *fakeACME) { a.failOrder = true })
	f.installToken(t)
	f.i.runDue(bg)
	if failed := f.notices("renewal_failed"); len(failed) != 1 || failed[0].NextRetry == "" {
		t.Fatalf("before the removal: %+v", failed)
	}
	if _, err := f.l.RemoveDNSToken(bg); err != nil {
		t.Fatal(err)
	}
	if failed := f.notices("renewal_failed"); len(failed) != 1 || failed[0].NextRetry != "" {
		t.Fatalf("after the removal: %+v", failed)
	}
}

func TestClosingTheListenerDoesNotWaitOnAHangingProviderForEachDueCleanup(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.i.runDue(bg)
	timers := newFakeTimers(f.clock)
	f.i.after = timers.after
	// Ensure one wake is queued before startup. The first timer is armed before
	// the loop consumes it. Only the second wait leaves us free to stage all
	// three cleanups without a pass racing the fake provider setup.
	f.i.wake()
	f.l.startIssuance()
	waitFor(t, func() bool { return timers.armedCount() >= 2 })
	dueCleanups(t, f)
	if open := f.openIntents(t); len(open) != 3 {
		t.Fatalf("before waking the issuer: got %d pending cleanups, want 3", len(open))
	}
	f.i.wake()
	waitHanging(t, f)
	start := time.Now()
	f.l.Close()
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("Close took %s", took)
	}
	if open := f.openIntents(t); len(open) != 3 {
		t.Fatalf("intents %+v", open)
	}
}

func TestADueCleanupPassStopsOnceItsContextEnds(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.i.runDue(bg)
	dueCleanups(t, f)
	ctx, cancel := context.WithCancel(bg)
	done := make(chan struct{})
	go func() { defer close(done); f.i.cleanupDue(ctx) }()
	waitHanging(t, f)
	start := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the pass went on after its context ended")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("took %s", took)
	}
	if open := f.openIntents(t); len(open) != 3 {
		t.Fatalf("intents %+v", open)
	}
}

// dueCleanups leaves three open intents due for cleanup, and the provider hanging.
func dueCleanups(t *testing.T, f *acmeFixture) {
	t.Helper()
	for _, id := range []string{"a", "b", "c"} {
		leftover(t, f, id, "value-"+id, true)
		if err := f.store.DeferChallengeCleanup(bg, id, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.dns.set(func(d *fakeDNS) { d.hang = true })
}

func waitHanging(t *testing.T, f *acmeFixture) {
	t.Helper()
	waitFor(t, func() bool {
		f.dns.mu.Lock()
		defer f.dns.mu.Unlock()
		return f.dns.hanging > 0
	})
}

// advancingTimers makes every wait pass at once, moving the fake clock by it.
func advancingTimers(clock *testClock) func(time.Duration) <-chan time.Time {
	return func(d time.Duration) <-chan time.Time {
		clock.Advance(d)
		ch := make(chan time.Time, 1)
		ch <- clock.Now()
		return ch
	}
}

func TestARecordThatNeverPropagatesFailsAtPropagationWithoutAcceptingAndIsDeleted(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.i.after = advancingTimers(f.clock)
	f.i.lookupTXT = func(context.Context, string) ([]string, error) { return nil, nil }
	f.i.runDue(bg)
	failed := f.notices("renewal_failed")
	if len(failed) != 1 || failed[0].Step != "propagation" {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	f.acme.mu.Lock()
	accepted := f.acme.accepted
	f.acme.mu.Unlock()
	if accepted != 0 || len(f.dns.values(f.dns.name())) != 0 || len(f.openIntents(t)) != 0 {
		t.Fatalf("accepted %d, records %v, intents %+v", accepted, f.dns.values(f.dns.name()), f.openIntents(t))
	}
}

func TestTheChallengeIsAcceptedOnlyOnceTheRecordPropagates(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.i.after = advancingTimers(f.clock)
	lookups := 0
	f.i.lookupTXT = func(ctx context.Context, name string) ([]string, error) {
		lookups++
		f.acme.mu.Lock()
		accepted := f.acme.accepted
		f.acme.mu.Unlock()
		if accepted != 0 {
			t.Errorf("accepted before lookup %d", lookups)
		}
		if lookups <= 3 {
			return []string{"something else"}, nil
		}
		return f.dns.lookup(ctx, name)
	}
	f.i.runDue(bg)
	if lookups != 4 || f.l.Status().State != "serving" {
		t.Fatalf("%d lookups, %+v", lookups, f.l.Status())
	}
}

func TestAnAccountKeyReadableByOthersFailsAtTheAccountStepAndIsNotUsed(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.i.runDue(bg)
	loosen(t, filepath.Join(f.dir, "acme", "account.key"))
	f.clock.Advance(60 * 24 * time.Hour)
	f.i.runDue(bg)
	if failed := f.notices("renewal_failed"); len(failed) != 1 || failed[0].Step != "account" {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	if countTries(f) != 1 {
		t.Fatalf("the refused key registered: %d registrations", countTries(f))
	}
}

func TestAnIssuedPairTheListenerRefusesFailsAtInstallAndTheOldPairIsStillServed(t *testing.T) {
	for name, change := range map[string]func(*fakeACME){
		"another name": func(a *fakeACME) { a.issueName = "other.adanext.si" },
		"expired":      func(a *fakeACME) { a.issueFrom, a.lifetime = -48*time.Hour, 24*time.Hour },
	} {
		t.Run(name, func(t *testing.T) {
			f := newACMEFixture(t)
			f.installToken(t)
			f.i.runDue(bg)
			old := f.l.Status().Certificate.SHA256
			f.clock.Advance(60 * 24 * time.Hour)
			f.acme.set(change)
			f.i.runDue(bg)
			failed := f.notices("renewal_failed")
			if len(failed) != 1 || failed[0].Step != "install" || failed[0].NextRetry != f.clock.Now().Add(time.Hour).Format(time.RFC3339) {
				t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
			}
			if got, err := handshake(t, f.address, f.ca); err != nil || got != old {
				t.Fatalf("served %s, %v; the old pair is %s", got, err, old)
			}
		})
	}
}

func TestARealIssuanceFailureReachesTheOwnersNetworkSessionWithNoAttemptOpen(t *testing.T) {
	hub := api.NewHub()
	t.Cleanup(hub.Close)
	var f *acmeFixture
	f = newACMEFixture(t, func(f *acmeFixture) {
		if err := f.store.CreateUser(bg, ownerAccount, "Local"); err != nil {
			t.Fatal(err)
		}
		f.handler = func(name, origin string) http.Handler {
			return api.NewWeb(f.store, hub, api.WebConfig{Name: name, Origin: origin, Owner: ownerAccount, Clock: time.Now}, api.Execution{Owner: ownerAccount, Listener: f.l})
		}
	})
	local := api.New(f.store, hub, func(*http.Request) (string, error) { return ownerAccount, nil }, api.Execution{Owner: ownerAccount, Listener: f.l})
	req := httptest.NewRequest("PATCH", "/v1/accounts/"+ownerAccount, strings.NewReader(`{"password_allowed":true}`))
	req.Header.Set("Idempotency-Key", "allow-password")
	callHandler(t, local, req)
	req = httptest.NewRequest("POST", "/v1/accounts/"+ownerAccount+"/enrollment-codes", strings.NewReader(`{}`))
	req.Header.Set("Idempotency-Key", "owner-code")
	var issued struct{ Code string }
	if err := json.Unmarshal(callHandler(t, local, req), &issued); err != nil || issued.Code == "" {
		t.Fatalf("code: %v", err)
	}
	// A pair from files serves the listener; its renewal through the issuer fails.
	cert, key := f.ca.valid(t)
	if _, err := f.l.InstallCertificate(bg, chosen(t, cert), chosen(t, key)); err != nil {
		t.Fatal(err)
	}
	f.installToken(t)
	f.acme.set(func(a *fakeACME) { a.failOrder = true })
	f.clock.Advance(60 * 24 * time.Hour)
	f.i.runDue(bg)
	origin := f.l.Status().Origin
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: f.ca.pool},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, f.address)
		},
	}}
	defer client.CloseIdleConnections()
	send := func(method, path, cookie, body string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, origin+path, strings.NewReader(body))
		if method != "GET" {
			req.Header.Set("Origin", origin)
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, data
	}
	if resp, body := send("POST", "/v1/enrollment/password", "", `{"code":"`+issued.Code+`","password":"a long enough password"}`); resp.StatusCode != 201 {
		t.Fatalf("enrollment: %d %s", resp.StatusCode, body)
	}
	resp, body := send("POST", "/v1/session/password", "", `{"account":"Local","password":"a long enough password"}`)
	if resp.StatusCode != 200 || len(resp.Cookies()) == 0 {
		t.Fatalf("login: %d %s", resp.StatusCode, body)
	}
	cookie := resp.Cookies()[0].Name + "=" + resp.Cookies()[0].Value
	resp, body = send("GET", "/v1/account", cookie, "")
	var account struct {
		Notices []api.Notice `json:"notices"`
	}
	if err := json.Unmarshal(body, &account); err != nil || resp.StatusCode != 200 {
		t.Fatalf("account: %d %s", resp.StatusCode, body)
	}
	if len(account.Notices) != 1 || account.Notices[0].Kind != "renewal_failed" || account.Notices[0].Step != "order" {
		t.Fatalf("notices %s", body)
	}
}

func TestTheZoneIDIsStoredInLowerCase(t *testing.T) {
	f := newACMEFixture(t)
	if _, err := f.l.InstallDNSToken(bg, chosen(t, []byte(f.dns.token)), strings.ToUpper(f.dns.zone)); err != nil {
		t.Fatal(err)
	}
	data, err := readPrivate(filepath.Join(f.dir, "acme", "dns.json"), maxSmallBytes)
	if err != nil || !strings.Contains(string(data), `"zone_id":"`+f.dns.zone+`"`) {
		t.Fatalf("dns.json %s, %v", data, err)
	}
}

func TestAHangingProviderWithoutAShutdownPutsTheCleanupOnItsBackoff(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	f.i.cleanupTimeout = 200 * time.Millisecond
	// A pair from files, so no issuance is due and the next wake is the cleanup's.
	cert, key := f.ca.valid(t)
	if _, err := f.l.InstallCertificate(bg, chosen(t, cert), chosen(t, key)); err != nil {
		t.Fatal(err)
	}
	leftover(t, f, "hung", "hung-value", true)
	if err := f.store.DeferChallengeCleanup(bg, "hung", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.dns.set(func(d *fakeDNS) { d.hang = true })
	f.i.cleanupDue(bg)
	open := f.openIntents(t)
	if len(open) != 1 || open[0].CleanupAttempts != 2 || open[0].NextCleanupAt != f.clock.Now().Add(2*time.Minute).Format(time.RFC3339Nano) {
		t.Fatalf("after a hanging pass: %+v", open)
	}
	if next := f.i.nextWake(); !next.Equal(f.clock.Now().Add(2 * time.Minute)) {
		t.Fatalf("the next wake is %s: a retry without backoff", next)
	}
}

func TestAnIssuanceThatTimesOutStillDeletesItsChallengeRecord(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	// Long enough for the order and the record's creation even when the provider answers slowly, as on
	// a busy runner, so the deadline falls in the lookup.
	f.i.issueTimeout = 3 * time.Second
	f.dns.set(func(d *fakeDNS) { d.delay = 400 * time.Millisecond })
	reached := make(chan struct{}, 1)
	f.i.lookupTXT = func(ctx context.Context, string string) ([]string, error) {
		select {
		case reached <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.i.runDue(bg)
	select {
	case <-reached:
	default:
		t.Fatal("the issuance ran out of time before the lookup")
	}
	if failed := f.notices("renewal_failed"); len(failed) != 1 || failed[0].Step != "propagation" {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	open := f.openIntents(t)
	if v := f.dns.values(f.dns.name()); len(v) != 0 && (len(open) != 1 || open[0].NextCleanupAt == "") {
		t.Fatalf("the record %v is left with intents %+v on no timer", v, open)
	}
	if len(f.dns.values(f.dns.name())) != 0 || len(open) != 0 {
		t.Fatalf("records %v, intents %+v", f.dns.values(f.dns.name()), open)
	}
}

func TestAnIntentForAHostThatComesBackIsClosedWithoutAnOrderAndItsNoticeFollowsTheName(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	// A pair from files for the host: no renewal is due while it is set.
	cert, key := f.ca.valid(t)
	if _, err := f.l.InstallCertificate(bg, chosen(t, cert), chosen(t, key)); err != nil {
		t.Fatal(err)
	}
	// Another name, without an address: issuance is off, so nothing is ordered for it.
	if _, err := f.l.Configure(bg, api.ListenerSetting{Enabled: true, Name: "other.adanext.si"}); err != nil {
		t.Fatal(err)
	}
	leftover(t, f, "back", "back-value", false)
	f.i.runDue(bg)
	if p := f.notices("cleanup_pending"); len(p) != 1 || !strings.Contains(p[0].Message, f.dns.name()) {
		t.Fatalf("while the other name is set: %+v", f.l.Status().Issuance.Notices)
	}
	if _, err := f.l.Configure(bg, api.ListenerSetting{Enabled: true, Address: f.address, Name: testHost}); err != nil {
		t.Fatal(err)
	}
	f.i.runDue(bg)
	if len(f.openIntents(t)) != 0 || len(f.dns.values(f.dns.name())) != 0 || f.acme.orderCount() != 0 {
		t.Fatalf("intents %+v, records %v, %d orders", f.openIntents(t), f.dns.values(f.dns.name()), f.acme.orderCount())
	}
	if p := f.notices("cleanup_pending"); len(p) != 0 {
		t.Fatalf("notices %+v", p)
	}
}

func TestANameChangedLateInAnIssuanceRecordsNothingAndTheLoopOrdersForTheNewNameAtOnce(t *testing.T) {
	f := newACMEFixture(t)
	other := "other.adanext.si"
	f.i.step = func(step string) error {
		if step == "record-created" {
			f.i.step = nil
			if _, err := f.l.Configure(bg, api.ListenerSetting{Enabled: true, Address: f.address, Name: other}); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	// The pair, issued for the old name, fails at install; the fakes then answer for the new name.
	install := f.i.install
	f.i.install = func(certPEM, keyPEM []byte) error {
		err := install(certPEM, keyPEM)
		if err != nil {
			f.acme.set(func(a *fakeACME) { a.host = other })
			f.dns.set(func(d *fakeDNS) { d.host = other })
		}
		return err
	}
	timers := newFakeTimers(f.clock)
	f.i.after = timers.after
	f.installToken(t)
	// The token's own wake is spent here: the loop's first pass issues anyway.
	<-f.i.kick
	ctx, cancel := context.WithCancel(bg)
	done := make(chan struct{})
	go func() { defer close(done); f.i.loop(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	// No timer is advanced: only the wake brings the second order.
	waitFor(t, func() bool { return f.acme.orderCount() == 2 && f.l.Status().State == "serving" })
	s := f.l.Status()
	if len(s.Issuance.Notices) != 0 || s.Issuance.State == "failed" || s.Certificate.Names[0] != other {
		t.Fatalf("status %+v", s)
	}
	f.dns.mu.Lock()
	records := len(f.dns.records)
	f.dns.mu.Unlock()
	if records != 0 || len(f.openIntents(t)) != 0 {
		t.Fatalf("%d records, intents %+v", records, f.openIntents(t))
	}
}

func TestClosingTheListenerCutsShortTheCleanupOfATimedOutIssuance(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	// Long enough for the order and the record's creation even when the provider answers slowly, as on
	// a busy runner, so the deadline falls in the lookup.
	f.i.issueTimeout = 3 * time.Second
	f.dns.set(func(d *fakeDNS) { d.delay = 400 * time.Millisecond })
	// The record is created; then public DNS never answers and the provider stops answering too.
	reached := make(chan struct{}, 1)
	f.i.lookupTXT = func(ctx context.Context, string string) ([]string, error) {
		f.dns.set(func(d *fakeDNS) { d.hang = true })
		select {
		case reached <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.l.startIssuance()
	select {
	case <-reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the issuance ran out of time before the lookup")
	}
	waitHanging(t, f)
	start := time.Now()
	f.l.Close()
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("Close took %s", took)
	}
	if open := f.openIntents(t); len(open) != 1 || open[0].CleanupAttempts != 0 {
		t.Fatalf("intents %+v: not left for the next start", open)
	}
}

func TestACreateCallThatHangsPastTheDeadlineLeavesNoRecordAndNoIntent(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	// Long enough for the order even when the provider answers slowly, so the deadline falls in the
	// create.
	f.i.issueTimeout = 3 * time.Second
	f.dns.set(func(d *fakeDNS) { d.hangCreate = true; d.delay = 400 * time.Millisecond })
	f.i.runDue(bg)
	if !f.dns.sawCreate() {
		t.Fatal("the issuance ran out of time before the create")
	}
	if failed := f.notices("renewal_failed"); len(failed) != 1 || failed[0].Step != "dns_create" {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	// Deleted by its value at once, or else put on the cleanup timer, which closes it.
	if len(f.dns.values(f.dns.name())) != 0 {
		open := f.openIntents(t)
		if len(open) != 1 || open[0].NextCleanupAt == "" {
			t.Fatalf("the record is left with intents %+v on no timer", open)
		}
		f.clock.Advance(time.Minute)
		f.i.cleanupDue(bg)
	}
	if v := f.dns.values(f.dns.name()); len(v) != 0 || len(f.openIntents(t)) != 0 {
		t.Fatalf("records %v, intents %+v", v, f.openIntents(t))
	}
}

// filesPair installs a valid pair from files, so no renewal is due for 60 days.
func filesPair(t *testing.T, f *acmeFixture) {
	t.Helper()
	cert, key := f.ca.valid(t)
	if _, err := f.l.InstallCertificate(bg, chosen(t, cert), chosen(t, key)); err != nil {
		t.Fatal(err)
	}
}

func TestAnIntentFromAnEarlierZoneIsLeftWithoutCallsAndCleanedWhenThatZoneReturns(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	filesPair(t, f)
	leftover(t, f, "zoned", "zoned-value", false)
	if _, err := f.l.InstallDNSToken(bg, chosen(t, []byte(f.dns.token)), strings.Repeat("0b", 16)); err != nil {
		t.Fatal(err)
	}
	before := f.dns.callCount()
	f.i.runDue(bg)
	f.clock.Advance(2 * time.Hour)
	f.i.runDue(bg)
	if f.dns.callCount() != before {
		t.Fatalf("%d calls in another zone", f.dns.callCount()-before)
	}
	open := f.openIntents(t)
	if len(open) != 1 || open[0].CleanupAttempts != 0 || open[0].NextCleanupAt != "" {
		t.Fatalf("intents %+v", open)
	}
	if p := f.notices("cleanup_pending"); len(p) != 1 || !strings.Contains(p[0].Message, f.dns.name()) || !strings.Contains(p[0].Message, "earlier zone") {
		t.Fatalf("notices %+v", f.l.Status().Issuance.Notices)
	}
	f.installToken(t)
	f.i.runDue(bg)
	if len(f.openIntents(t)) != 0 || len(f.dns.values(f.dns.name())) != 0 || len(f.notices("cleanup_pending")) != 0 {
		t.Fatalf("after the zone returned: intents %+v, records %v", f.openIntents(t), f.dns.values(f.dns.name()))
	}
}

func TestADeleteAnswered404WithoutTheRecordMissingCodeLeavesTheIntentOnItsBackoff(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	filesPair(t, f)
	leftover(t, f, "kept", "kept-value", true)
	f.dns.set(func(d *fakeDNS) { d.plain404 = true })
	f.i.runDue(bg)
	open := f.openIntents(t)
	if len(open) != 1 || open[0].CleanupAttempts != 1 || open[0].NextCleanupAt != f.clock.Now().Add(time.Minute).Format(time.RFC3339Nano) {
		t.Fatalf("intents %+v", open)
	}
}

func TestTheForeignRecordNoticeSurvivesARestartAndClearsOnceTheRecordIsGone(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	filesPair(t, f)
	id := f.dns.add("foreign-value")
	f.restart(t)
	f.i.reconcileAll(bg)
	if n := f.notices("foreign_record"); len(n) != 1 || len(f.dns.values(f.dns.name())) != 1 {
		t.Fatalf("after the restart: notices %+v, records %v", f.l.Status().Issuance.Notices, f.dns.values(f.dns.name()))
	}
	f.dns.set(func(d *fakeDNS) { delete(d.records, id) })
	if next := f.i.runDue(bg); !next.Equal(f.clock.Now().Add(time.Hour)) {
		t.Fatalf("the next listing is at %s", next)
	}
	f.clock.Advance(time.Hour)
	f.i.runDue(bg)
	if n := f.notices("foreign_record"); len(n) != 0 || f.acme.orderCount() != 0 {
		t.Fatalf("notices %+v, %d orders", n, f.acme.orderCount())
	}
}

func TestAValidPairFromFilesOutranksAPendingRetry(t *testing.T) {
	f := newACMEFixture(t)
	f.acme.set(func(a *fakeACME) { a.failOrder = true })
	f.installToken(t)
	f.i.runDue(bg)
	if len(f.notices("renewal_failed")) != 1 {
		t.Fatal("no failure")
	}
	filesPair(t, f)
	if s := f.l.Status().Issuance; len(f.notices("renewal_failed")) != 0 || s.State != "idle" || s.NextRenewal != testNow.Add(60*24*time.Hour).Format(time.RFC3339) {
		t.Fatalf("with a valid pair: %+v", s)
	}
	f.clock.Advance(time.Hour)
	f.i.runDue(bg)
	if countTries(f) != 1 {
		t.Fatalf("%d tries: the pair was replaced at the retry", countTries(f))
	}
	data, err := readPrivate(filepath.Join(f.dir, "acme", "state.json"), maxSmallBytes)
	if err != nil || !strings.Contains(string(data), `"backoff_seconds":3600`) || !strings.Contains(string(data), `"last_failure":null`) || !strings.Contains(string(data), `"next_try":""`) {
		t.Fatalf("state.json %s, %v", data, err)
	}
}

// refusingStore fails every write that moves an intent on, as a full disk would.
type refusingStore struct{ intentStore }

func (refusingStore) DeferChallengeCleanup(context.Context, string, time.Time) error {
	return errors.New("disk full")
}

func (refusingStore) CloseChallengeIntent(context.Context, string, time.Time) error {
	return errors.New("disk full")
}

func TestAStoreThatRefusesWritesDoesNotMakeCleanupRetryEverySecond(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	filesPair(t, f)
	leftover(t, f, "stuck", "stuck-value", true)
	// One deferral the store did record, now in the past: one attempt, due.
	if err := f.store.DeferChallengeCleanup(bg, "stuck", f.clock.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.dns.set(func(d *fakeDNS) { d.failDelete, d.failList = true, true })
	f.i.store = refusingStore{f.store}
	// The store cannot move the intent on, yet each round waits longer: 2, 4, then 8 minutes.
	for _, wait := range []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute} {
		before := f.dns.callCount()
		f.i.cleanupDue(bg)
		if f.dns.callCount() == before {
			t.Fatalf("not tried when due (wait %s)", wait)
		}
		if next := f.i.nextWake(); !next.Equal(f.clock.Now().Add(wait)) {
			t.Fatalf("the next wake is %s, want %s", next, f.clock.Now().Add(wait))
		}
		tried := f.dns.callCount()
		f.i.cleanupDue(bg)
		if f.dns.callCount() != tried {
			t.Fatalf("tried again at once: %d more calls", f.dns.callCount()-tried)
		}
		f.clock.Advance(wait)
	}
}

func TestOnceTheStoreRecoversTheHoldMatchesTheRetryItRecords(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	filesPair(t, f)
	leftover(t, f, "stuck", "stuck-value", true)
	if err := f.store.DeferChallengeCleanup(bg, "stuck", f.clock.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.dns.set(func(d *fakeDNS) { d.failDelete, d.failList = true, true })
	f.i.store = refusingStore{f.store}
	for range 3 {
		f.i.cleanupDue(bg)
		f.clock.Advance(f.i.nextWake().Sub(f.clock.Now()))
	}
	// The store works again; the provider still fails, so the cleanup is deferred and recorded.
	f.i.store = f.store
	f.i.cleanupDue(bg)
	f.clock.Advance(f.i.nextWake().Sub(f.clock.Now()))
	f.i.cleanupDue(bg)
	open, err := f.store.OpenChallengeIntents(bg)
	if err != nil || len(open) != 1 {
		t.Fatalf("open intents %+v, %v", open, err)
	}
	if next := f.i.nextWake(); stamp(next) != open[0].NextCleanupAt {
		t.Fatalf("the loop wakes at %s, the store and the notice say %s", stamp(next), open[0].NextCleanupAt)
	}
}

func TestAFailedForeignRecheckWaitsAnHourBeforeListingAgain(t *testing.T) {
	f := newACMEFixture(t)
	f.installToken(t)
	filesPair(t, f)
	f.dns.add("foreign-value")
	f.i.reconcileAll(bg)
	if len(f.notices("foreign_record")) != 1 {
		t.Fatal("no foreign notice")
	}
	f.clock.Advance(time.Hour)
	f.dns.set(func(d *fakeDNS) { d.failList = true })
	before := f.dns.callCount()
	if next := f.i.runDue(bg); !next.Equal(f.clock.Now().Add(time.Hour)) {
		t.Fatalf("after a failed listing the next one is at %s", next)
	}
	if f.dns.callCount() != before+1 {
		t.Fatalf("%d calls for one recheck", f.dns.callCount()-before)
	}
	f.i.runDue(bg)
	if f.dns.callCount() != before+1 {
		t.Fatalf("listed again at once: %d calls", f.dns.callCount()-before)
	}
}

func TestTheNoticesAreReadWithoutTheListenersLock(t *testing.T) {
	f := newACMEFixture(t)
	f.acme.set(func(a *fakeACME) { a.failOrder = true })
	f.installToken(t)
	f.i.runDue(bg)
	f.l.mu.Lock()
	defer f.l.mu.Unlock()
	done := make(chan []api.Notice, 1)
	go func() { done <- f.l.Notices() }()
	select {
	case n := <-done:
		if len(n) != 1 || n[0].Kind != "renewal_failed" {
			t.Fatalf("notices %+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the notices waited on the listener's lock")
	}
}
