package store

import (
	"errors"
	"testing"
	"time"
)

func TestAChallengeIntentIsRecordedOpenThenGetsItsRecordIDAndClosesOnce(t *testing.T) {
	s := openTestStore(t)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	in := ChallengeIntent{ID: "i1", Host: "home.adanext.si", ZoneID: "0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a", RecordName: "_acme-challenge.home.adanext.si", TXTValue: "value-1", OrderURL: "https://acme.test/order/1"}
	if err := s.OpenChallengeIntent(ctx, in, at); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenChallengeIntent(ctx, in, at); err == nil {
		t.Fatal("a second intent with the same id was recorded")
	}
	open, err := s.OpenChallengeIntents(ctx)
	if err != nil || len(open) != 1 {
		t.Fatalf("open intents = %+v, %v", open, err)
	}
	got := open[0]
	if got.ZoneID != in.ZoneID || got.ID != "i1" || got.State != "open" || got.RecordID != "" || got.TXTValue != "value-1" || got.OrderURL != in.OrderURL || got.RecordName != in.RecordName || got.Host != in.Host || got.CleanupAttempts != 0 || got.CreatedAt != stamp(at) || got.ClosedAt != "" || got.NextCleanupAt != "" {
		t.Fatalf("intent = %+v", got)
	}
	if err := s.SetChallengeRecord(ctx, "i1", "rec-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChallengeRecord(ctx, "missing", "rec-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing intent's record: %v", err)
	}
	next := at.Add(time.Minute)
	if err := s.DeferChallengeCleanup(ctx, "i1", next); err != nil {
		t.Fatal(err)
	}
	open, _ = s.OpenChallengeIntents(ctx)
	if open[0].RecordID != "rec-1" || open[0].CleanupAttempts != 1 || open[0].NextCleanupAt != stamp(next) {
		t.Fatalf("after a failed cleanup = %+v", open[0])
	}
	if err := s.CloseChallengeIntent(ctx, "i1", next); err != nil {
		t.Fatal(err)
	}
	if open, err := s.OpenChallengeIntents(ctx); err != nil || len(open) != 0 {
		t.Fatalf("open after closing = %+v, %v", open, err)
	}
	var state, closed string
	if err := s.db.QueryRow("SELECT state,closed_at FROM acme_challenge_intents WHERE id='i1'").Scan(&state, &closed); err != nil || state != "closed" || closed != stamp(next) {
		t.Fatalf("closed row = %s %s %v", state, closed, err)
	}
	if err := s.CloseChallengeIntent(ctx, "i1", next); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closing twice: %v", err)
	}
	if err := s.DeferChallengeCleanup(ctx, "i1", next); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deferring a closed intent: %v", err)
	}
}

func TestTheIntentTableRefusesAnUnknownState(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.db.Exec("INSERT INTO acme_challenge_intents(id,host,zone_id,record_name,txt_value,order_url,state,created_at,cleanup_attempts) VALUES('x','h','z','n','v','o','pending','now',0)"); err == nil {
		t.Fatal("an unknown state was stored")
	}
}

func TestOpenChallengeIntentsAreListedOldestFirst(t *testing.T) {
	s := openTestStore(t)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i, id := range []string{"b", "a", "c"} {
		if err := s.OpenChallengeIntent(ctx, ChallengeIntent{ID: id, Host: "h.example", RecordName: "_acme-challenge.h.example", TXTValue: id, OrderURL: "o"}, at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	open, err := s.OpenChallengeIntents(ctx)
	if err != nil || len(open) != 3 || open[0].ID != "b" || open[1].ID != "a" || open[2].ID != "c" {
		t.Fatalf("open = %+v, %v", open, err)
	}
}
