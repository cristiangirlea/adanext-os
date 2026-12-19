package executor

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cristiangirlea/ada-os/internal/store"
)

func TestResultUsageSurvivesArtifactBoundingAndReopening(t *testing.T) {
	e, s, dir, _ := testExecutor(t, "happy")
	ctx := context.Background()
	a, err := s.AttemptByID(ctx, "attempt")
	if err != nil {
		t.Fatal(err)
	}
	// Usage events and result totals overlap. Only the result may count.
	if err := e.append(a, "usage", []byte(`{"event":{"kind":"usage","usage":{"input_tokens":999}}}`), ""); err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(map[string]any{"result": map[string]any{"backend": "codex", "status": "ok", "input_tokens": 100, "output_tokens": 10, "cache_read_tokens": 80, "cost_usd": 0.01, "cost_is_estimate": true, "final": strings.Repeat("f", 100<<10)}, "extra": strings.Repeat("x", 300<<10)})
	if err != nil {
		t.Fatal(err)
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatal(err)
	}
	if err := e.result(a, m, line); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, "u", "attempt", 0)
	if err != nil || !strings.Contains(string(events[1].Payload), `"payload_ref":"artifact"`) {
		t.Fatalf("not bounded: %+v %v", events, err)
	}
	other, err := store.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	task, err := other.Task(ctx, "u", "task")
	if err != nil {
		t.Fatal(err)
	}
	if *task.History.Usage.Tokens.Value != 110 || task.History.Usage.Cost.Status != "estimated" {
		t.Fatalf("history %+v", task.History)
	}
}

func TestAResultEventFailureRollsBackItsUsageProjection(t *testing.T) {
	e, s, _, _ := testExecutor(t, "happy")
	ctx := context.Background()
	a, err := s.AttemptByID(ctx, "attempt")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DoOwned(ctx, a.ID, a.OwnershipGeneration, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER refuse_result BEFORE INSERT ON events WHEN NEW.kind='result' BEGIN SELECT RAISE(ABORT,'test result write failure'); END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	line := []byte(`{"result":{"backend":"codex","status":"ok","input_tokens":123}}`)
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatal(err)
	}
	if err := e.result(a, m, line); err == nil {
		t.Fatal("result write succeeded")
	}
	task, err := s.Task(ctx, "u", "task")
	if err != nil {
		t.Fatal(err)
	}
	if task.History.Usage.Tokens.Value != nil {
		t.Fatal("usage survived a rolled back result event")
	}
}
