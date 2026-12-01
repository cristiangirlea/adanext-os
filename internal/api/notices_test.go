package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// poll reads the signed-in account as an open page's minute poll does: with Ada-Poll: 1.
func (f *netFixture) poll(t *testing.T, cookie string) reply {
	t.Helper()
	req, err := http.NewRequest("GET", f.server.URL+"/v1/account", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = testRPID
	req.Header.Set("Ada-Poll", "1")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	resp, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return readReply(t, resp)
}

func accountNotices(t *testing.T, r reply) []Notice {
	t.Helper()
	var body struct {
		Notices *[]Notice `json:"notices"`
	}
	if r.status != 200 || json.Unmarshal(r.body, &body) != nil || body.Notices == nil {
		t.Fatalf("account: %d %s", r.status, r.body)
	}
	return *body.Notices
}

func TestTheOwnersAccountCarriesTheListenerNoticesAndAnotherAccountsAnEmptyList(t *testing.T) {
	notice := Notice{ID: "n1", Kind: "renewal_failed", At: "2026-12-01T10:00:00Z", Step: "propagation", NextRetry: "2026-12-01T11:00:00Z", Message: "The challenge record did not appear in public DNS in time."}
	l := &fakeListener{status: ListenerStatus{Issuance: ListenerIssuance{Notices: []Notice{notice}}}}
	f := newWebFixture(t, testUI, func(e *Execution) { e.Listener = l })
	// No attempt is open: the notice reaches the owner through the account alone.
	f.exec(t, "DELETE FROM attempts")
	owner := f.mustEnroll(t, f.newCode(t, "local"), newSoftKey(t))
	_, code := f.account(t, "Vera", false)
	vera := f.mustEnroll(t, code, newSoftKey(t))
	for _, read := range []func(*testing.T, string) reply{func(t *testing.T, c string) reply { return f.call(t, "GET", "/v1/account", c, nil) }, f.poll} {
		if got := accountNotices(t, read(t, owner)); len(got) != 1 || got[0] != notice {
			t.Fatalf("the owner's notices = %+v", got)
		}
		if got := accountNotices(t, read(t, vera)); len(got) != 0 {
			t.Fatalf("another account's notices = %+v", got)
		}
	}
	l.mu.Lock()
	l.status.Issuance.Notices = nil
	l.mu.Unlock()
	if got := accountNotices(t, f.call(t, "GET", "/v1/account", owner, nil)); len(got) != 0 {
		t.Fatalf("no notices = %+v", got)
	}
}

func TestTheOwnersAccountWithoutAListenerCarriesNoNotices(t *testing.T) {
	f := newWebFixture(t, testUI)
	owner := f.mustEnroll(t, f.newCode(t, "local"), newSoftKey(t))
	if got := accountNotices(t, f.call(t, "GET", "/v1/account", owner, nil)); len(got) != 0 {
		t.Fatalf("notices = %+v", got)
	}
}

func TestAnOwnerPagePolledEveryMinuteStillExpiresEightIdleHoursAfterItsLastRealUse(t *testing.T) {
	f := newWebFixture(t, testUI)
	owner := f.mustEnroll(t, f.newCode(t, "local"), newSoftKey(t))
	f.clock.Advance(time.Hour)
	if !f.signedIn(t, owner) {
		t.Fatal("not signed in")
	}
	lastUse := f.clock.Now()
	for f.clock.Now().Before(lastUse.Add(sessionIdle - time.Minute)) {
		f.clock.Advance(time.Minute)
		if r := f.poll(t, owner); r.status != 200 {
			t.Fatalf("a poll %s after the last use: %d %s", f.clock.Now().Sub(lastUse), r.status, r.body)
		}
	}
	f.clock.Advance(time.Minute)
	if r := f.poll(t, owner); r.status != 401 {
		t.Fatalf("a poll eight idle hours after the last use: %d %s", r.status, r.body)
	}
}

func TestARequestWithoutThePollHeaderStillRefreshesTheSession(t *testing.T) {
	f := newWebFixture(t, testUI)
	owner := f.mustEnroll(t, f.newCode(t, "local"), newSoftKey(t))
	for range 3 {
		f.clock.Advance(sessionIdle - time.Hour)
		if !f.signedIn(t, owner) {
			t.Fatalf("expired though it was used within eight hours")
		}
	}
	// Any other value of the header withholds nothing.
	f.clock.Advance(sessionIdle - time.Hour)
	req, err := http.NewRequest("GET", f.server.URL+"/v1/account", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = testRPID
	req.Header.Set("Ada-Poll", "0")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: owner})
	resp, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if r := readReply(t, resp); r.status != 200 {
		t.Fatalf("Ada-Poll: 0: %d", r.status)
	}
	f.clock.Advance(sessionIdle - time.Hour)
	if !f.signedIn(t, owner) {
		t.Fatal("Ada-Poll: 0 withheld the refresh")
	}
}

func TestAnOwnerPollIsAnsweredWhileTheListenersLockIsHeld(t *testing.T) {
	notice := Notice{ID: "n1", Kind: "expiry_warning", At: "2026-12-01T10:00:00Z", Message: "The certificate expires soon."}
	l := &fakeListener{status: ListenerStatus{Issuance: ListenerIssuance{Notices: []Notice{notice}}}, held: make(chan struct{})}
	f := newWebFixture(t, testUI, func(e *Execution) { e.Listener = l })
	owner := f.mustEnroll(t, f.newCode(t, "local"), newSoftKey(t))
	defer close(l.held)
	done := make(chan []Notice, 1)
	go func() { done <- accountNotices(t, f.poll(t, owner)) }()
	select {
	case got := <-done:
		if len(got) != 1 || got[0] != notice {
			t.Fatalf("notices %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the poll waited on the listener's lock")
	}
}
