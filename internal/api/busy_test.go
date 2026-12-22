package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/cristiangirlea/ada-os/internal/store"
)

func isBusyReply(t *testing.T, r reply) bool {
	t.Helper()
	return r.status == http.StatusServiceUnavailable && r.header.Get("Retry-After") == "2" && bytes.Equal(bytes.TrimSpace(r.body), marshal(t, errorBody{"busy", "server busy"}))
}

func TestAnyWriteThatOutwaitsTheWriterLockIsBusyAndCanBeSentAgain(t *testing.T) {
	t.Parallel()
	f := newNetFixture(t)
	passkey := newSoftKey(t)
	expired := f.mustEnroll(t, f.newCode(t, "local"), passkey)
	f.clock.Advance(sessionIdle)
	idle := f.mustLogin(t, passkey)
	f.clock.Advance(sessionTouch)
	leaving := f.mustLogin(t, passkey)
	_, code := f.account(t, "Eve", true)
	const password = "a password long enough"
	if r := f.call(t, "POST", "/v1/enrollment/password", "", map[string]any{"code": code, "password": password}); r.status != 201 {
		t.Fatalf("enroll a password: %d %s", r.status, r.body)
	}
	options := f.call(t, "POST", "/v1/session/passkey/options", "", nil).json(t)
	assertion := map[string]any{"ceremony": options["ceremony"], "credential": passkey.get(t, options["options"].(map[string]any), testOrigin)}
	local := func(method, path, key, match string, body any) func(*testing.T) reply {
		return func(t *testing.T) reply {
			req := httptest.NewRequest(method, path, bytes.NewReader(marshal(t, body)))
			req.Header.Set("Idempotency-Key", key)
			if match != "" {
				req.Header.Set("If-Match", match)
			}
			rec := httptest.NewRecorder()
			f.local.ServeHTTP(rec, req)
			return readReply(t, rec.Result())
		}
	}
	writes := []struct {
		name string
		send func(*testing.T) reply
		done int
	}{
		{"a task's change", local("POST", "/v1/tasks/t/ready", "ready", "0", nil), 200},
		{"a new account", local("POST", "/v1/accounts", "mallory", "", map[string]any{"name": "Mallory"}), 201},
		{"a finding", local("POST", "/v1/tasks/t/findings", "finding", "", map[string]string{"body": "rename it"}), 201},
		{"a sign-in", func(t *testing.T) reply {
			return f.call(t, "POST", "/v1/session/password", "", map[string]any{"account": "Eve", "password": password})
		}, 200},
		// Its ceremony is used up: the person begins a new one.
		{"a passkey sign-in", func(t *testing.T) reply { return f.call(t, "POST", "/v1/session/passkey", "", assertion) }, 400},
		{"a sign-out", func(t *testing.T) reply { return f.call(t, "POST", "/v1/session/logout", leaving, map[string]any{}) }, 204},
		{"a read that refreshes its session", func(t *testing.T) reply { return f.call(t, "GET", "/v1/account", idle, nil) }, 200},
		{"a read that ends its expired session", func(t *testing.T) reply { return f.call(t, "GET", "/v1/account", expired, nil) }, 401},
	}
	// Held by another store, as another process would, so the writes have all of their own connections.
	database, err := f.probe("SELECT file FROM pragma_database_list WHERE name='main'")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Open(t.Context(), string(database[0]))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	release := holdTaskWriter(t, other)
	defer release()
	t.Run("locked", func(t *testing.T) {
		for _, w := range writes {
			t.Run(w.name, func(t *testing.T) {
				t.Parallel()
				if r := w.send(t); !isBusyReply(t, r) {
					t.Fatalf("%d %s, Retry-After=%q", r.status, r.body, r.header.Get("Retry-After"))
				}
			})
		}
	})
	release()
	for _, w := range writes {
		if r := w.send(t); r.status != w.done {
			t.Errorf("%s sent again: %d %s", w.name, r.status, r.body)
		}
	}
	f.mustLogin(t, passkey)
}

func TestARefineTheWriterLockRefusesPartWayCanBeSentAgain(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][]string{
		"recording the commit":  {"commit ra", "commit ra", "remove ra"},
		"recording the removal": {"commit ra", "remove ra", "remove ra"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newReviewFixture(t, store.Failed, "ended_failed", "")
			var once sync.Once
			release := func() {}
			lock := func() { once.Do(func() { release = holdTaskWriter(t, f.s) }) }
			if name == "recording the commit" {
				f.reviewer.commitFn = func() (string, error) { lock(); return reviewedCommit, nil }
			} else {
				f.reviewer.removeFn = lock
			}
			status, data := f.do(t, "alice", "POST", "/v1/tasks/rt/refine", "refine", "4", refineBody)
			release()
			if status != 503 || !bytes.Contains(data, []byte(`"error":"busy"`)) || len(f.runner.launches()) != 0 {
				t.Fatalf("refine = %d %s, launches %v", status, data, f.runner.launches())
			}
			status, data = f.do(t, "alice", "POST", "/v1/tasks/rt/refine", "refine", "4", refineBody)
			if status != 200 {
				t.Fatalf("sent again = %d %s", status, data)
			}
			started := decodeJSON[startedTaskJSON](t, data)
			if got := f.runner.launches(); len(got) != 1 || got[0] != started.AttemptID {
				t.Fatalf("launches %v, started %s", got, started.AttemptID)
			}
			if calls := f.reviewer.recorded(); !slices.Equal(calls, want) {
				t.Fatalf("calls %v, want %v", calls, want)
			}
		})
	}
}

func TestOnlyTheWriterLockIsAnsweredBusy(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		busy bool
	}{
		"the lock":                           {fmt.Errorf("snapshot: %w", store.ErrWriterBusy), true},
		"the lock and a failed cleanup":      {errors.Join(store.ErrWriterBusy, errors.New("remove artifact: denied")), true},
		"a cancelled wait":                   {context.Canceled, false},
		"a lock error from inside the write": {errors.New("database is locked"), false},
	} {
		w := httptest.NewRecorder()
		storeError(w, tc.err)
		if r := readReply(t, w.Result()); isBusyReply(t, r) != tc.busy || (!tc.busy && r.status != 500) || (!tc.busy && r.header.Get("Retry-After") != "") {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
}
