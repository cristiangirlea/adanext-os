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
	return f.read(t, cookie, "/v1/account", "Ada-Poll", "1")
}

func (f *netFixture) read(t *testing.T, cookie, path, header, value string) reply {
	t.Helper()
	req, err := http.NewRequest("GET", f.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = testRPID
	req.Header.Set(header, value)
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

func TestAnUnattendedPageOnARunningTaskStillExpiresAfterEightIdleHours(t *testing.T) {
	f := newWebFixture(t, testUI)
	owner := f.mustEnroll(t, f.newCode(t, "local"), newSoftKey(t))
	for minute := 1; minute < int(sessionIdle/time.Minute); minute++ {
		f.clock.Advance(time.Minute)
		if r := f.read(t, owner, "/v1/tasks/t", "Ada-Poll", "1"); r.status != 200 {
			t.Fatalf("the task %d minutes after the last use: %d %s", minute, r.status, r.body)
		}
		// A browser's EventSource reopens a dropped stream itself and cannot send Ada-Poll.
		if minute%60 == 0 {
			f.openStream(t, owner).Body.Close()
		}
	}
	f.clock.Advance(time.Minute)
	if r := f.read(t, owner, "/v1/tasks/t", "Ada-Poll", "1"); r.status != 401 {
		t.Fatalf("the task eight idle hours after the last use: %d %s", r.status, r.body)
	}
}

func TestAPollOrStreamIsRefusedOnceItsSessionIsSevenDaysOldOrRevoked(t *testing.T) {
	marks := map[string][3]string{
		"a poll":   {"/v1/tasks/t", "Ada-Poll", "1"},
		"a stream": {"/v1/attempts/a/events", "Accept", "text/event-stream"},
	}
	for what, mark := range marks {
		f := newWebFixture(t, testUI)
		key := newSoftKey(t)
		old := f.mustEnroll(t, f.newCode(t, "local"), key)
		for used := time.Duration(0); used < sessionAbsolute-time.Hour; used += time.Hour {
			f.clock.Advance(time.Hour)
			if !f.signedIn(t, old) {
				t.Fatalf("signed out %s after signing in", used)
			}
		}
		// No other request may come first: one that finds the session expired deletes it.
		f.clock.Advance(time.Hour)
		if r := f.read(t, old, mark[0], mark[1], mark[2]); r.status != 401 {
			t.Fatalf("%s of a session seven days old: %d", what, r.status)
		}
		revoked := f.mustLogin(t, key)
		if r := f.call(t, "POST", "/v1/session/logout", revoked, map[string]any{}); r.status >= 300 {
			t.Fatalf("logout: %d %s", r.status, r.body)
		}
		if r := f.read(t, revoked, mark[0], mark[1], mark[2]); r.status != 401 {
			t.Fatalf("%s of a revoked session: %d", what, r.status)
		}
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
