package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cristiangirlea/ada-os/internal/store"
)

func TestTaskHistoryIsScopedAndListsOnlyCountsUntilDetailIsRead(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := create(t, f, "usage-task", "usage")["id"].(string)
	for _, a := range []struct{ id, task, actor, run string }{{"first", id, "alice", "one"}, {"second", id, "alice", "two"}, {"foreign-attempt", "foreign", "bob", "private"}} {
		if a.task == "foreign" {
			if err := f.s.CreateTask(ctx, "bob", "foreign", "b", "private", "private"); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.s.CreateAttempt(ctx, store.Attempt{ID: a.id, Task: a.task, Actor: a.actor, Backend: "codex", Executor: "local", State: "ended_failed", OwnershipGeneration: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Do(ctx, a.actor, "run-"+a.id, a.id, nil, func(tx *store.Tx) ([]byte, error) {
			_, err := tx.ExecContext(ctx, "UPDATE attempts SET run_id=? WHERE id=?", a.run, a.id)
			return []byte("ok"), err
		}); err != nil {
			t.Fatal(err)
		}
		if err := f.s.AppendEvent(ctx, a.actor, store.Event{Attempt: a.id, Seq: 1, Time: "now", Kind: "result", Payload: json.RawMessage(`{"result":{"backend":"codex","input_tokens":100,"output_tokens":10,"cost_usd":0.1,"cost_is_estimate":true}}`)}); err != nil {
			t.Fatal(err)
		}
	}
	code, body := f.request(t, "GET", "/v1/tasks/"+id, "", "", nil)
	var task struct {
		AttemptCount int               `json:"attempt_count"`
		History      store.TaskHistory `json:"history"`
	}
	if code != 200 || json.Unmarshal(body, &task) != nil || task.AttemptCount != 2 || len(task.History.Attempts) != 2 || *task.History.Usage.Tokens.Value != 220 || task.History.Usage.Cost.Status != "estimated" {
		t.Fatalf("detail: %d %s", code, body)
	}
	code, body = f.request(t, "GET", "/v1/tasks", "", "", nil)
	var listed []map[string]json.RawMessage
	if code != 200 || json.Unmarshal(body, &listed) != nil || len(listed) != 1 || string(listed[0]["attempt_count"]) != "2" || listed[0]["history"] != nil {
		t.Fatalf("listing: %d %s", code, body)
	}
	addCoOwner(t, f.s, "a")
	if err := removeMember(ctx, f.s, "a", "alice"); err != nil {
		t.Fatal(err)
	}
	code, body = f.request(t, "GET", "/v1/tasks/"+id, "", "", nil)
	if code != 404 {
		t.Fatalf("removed member: %d %s", code, body)
	}
}

func TestAcceptResponseKeepsRecordedUsageAndHistory(t *testing.T) {
	t.Parallel()
	f := newReviewFixture(t, store.AwaitingReview, "ended_ok", reviewedCommit)
	f.setTip(reviewedCommit)
	ctx := context.Background()
	if err := f.s.AppendEvent(ctx, "alice", store.Event{Attempt: "ra", Seq: 1, Time: "now", Kind: "result", Payload: json.RawMessage(`{"result":{"backend":"codex","input_tokens":123,"cost_usd":0.01,"cost_is_estimate":true}}`)}); err != nil {
		t.Fatal(err)
	}
	status, data := f.do(t, "erin", "POST", "/v1/tasks/rt/accept", "usage-accept", "4", map[string]any{"commit": reviewedCommit, "generation": 0})
	var accepted struct {
		Task taskJSON `json:"task"`
	}
	if status != 200 || json.Unmarshal(data, &accepted) != nil {
		t.Fatalf("accept: %d %s", status, data)
	}
	if accepted.Task.AttemptCount != 1 || accepted.Task.History == nil || len(accepted.Task.History.Attempts) != 1 || accepted.Task.History.Usage.Tokens.Value == nil || *accepted.Task.History.Usage.Tokens.Value != 123 {
		t.Fatalf("history lost after accept: %s", data)
	}
}

func TestACreatedTaskAnswersWithAnEmptyHistory(t *testing.T) {
	f := newFixture(t)
	task := create(t, f, "usage-create", "new task")
	history, ok := task["history"].(map[string]any)
	if !ok || task["attempt_count"] != float64(0) {
		t.Fatalf("create reply: %v", task)
	}
	attempts, ok := history["attempts"].([]any)
	usage, _ := history["usage"].(map[string]any)
	tokens, _ := usage["tokens"].(map[string]any)
	if !ok || len(attempts) != 0 || tokens["status"] != "unknown" {
		t.Fatalf("history: %v", history)
	}
}
