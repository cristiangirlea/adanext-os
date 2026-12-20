package store

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestUsageKeepsMissingDistinctFromZeroAndCountsCachesOnce(t *testing.T) {
	for _, tc := range []struct {
		name, result, tokens, cost string
		want                       int64
	}{
		{"missing", `{}`, "unknown", "unknown", 0},
		{"legacy zero", `{"input_tokens":0,"cost_usd":0}`, "unknown", "unknown", 0},
		{"codex inclusive", `{"backend":"codex","input_tokens":100,"output_tokens":10,"cache_read_tokens":80}`, "reported", "unknown", 110},
		{"claude exclusive", `{"backend":"claude","input_tokens":100,"output_tokens":10,"cache_read_tokens":80,"cache_write_tokens":5,"cost_usd":0.12}`, "reported", "reported", 195},
		{"explicit zero", `{"usage_metadata":{"input_semantics":"inclusive_cache","status":"reported","cost_status":"reported"}}`, "reported", "reported", 0},
		{"estimate", `{"input_tokens":12,"cost_usd":0.02,"usage_metadata":{"input_semantics":"inclusive_cache","status":"estimated","cost_status":"estimated"}}`, "estimated", "estimated", 12},
		{"missing metadata wins", `{"backend":"codex","input_tokens":12,"cost_usd":0.02,"usage_metadata":{"input_semantics":"inclusive_cache","status":"missing","cost_status":"missing"}}`, "unknown", "unknown", 0},
		{"unknown semantics", `{"input_tokens":12,"usage_metadata":{"input_semantics":"new","status":"reported"}}`, "unknown", "unknown", 0},
		{"bad cache", `{"backend":"codex","input_tokens":10,"cache_read_tokens":11}`, "unknown", "unknown", 0},
		{"negative", `{"backend":"claude","input_tokens":-1,"cost_usd":-1}`, "unknown", "unknown", 0},
		{"overflow", `{"backend":"claude","input_tokens":9223372036854775807,"output_tokens":1}`, "unknown", "unknown", 0},
		{"unsafe browser integer", `{"backend":"claude","input_tokens":9007199254740992}`, "unknown", "unknown", 0},
		{"null", `null`, "unknown", "unknown", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := UsageFromResult([]byte(`{"result":`+tc.result+`}`), "")
			if u.Tokens.Status != tc.tokens || u.Cost.Status != tc.cost {
				t.Fatalf("got %+v", u)
			}
			if tc.tokens == "unknown" {
				if u.Tokens.Value != nil {
					t.Fatal("unknown became a number")
				}
			} else if u.Tokens.Value == nil || *u.Tokens.Value != tc.want {
				t.Fatalf("tokens %+v", u.Tokens)
			}
		})
	}
}

func TestUsageSplitsInputIncludingCacheFromOutput(t *testing.T) {
	for _, tc := range []struct {
		backend, result string
		input, output   int64
	}{
		{"codex", `{"input_tokens":100,"output_tokens":10,"cache_read_tokens":80}`, 100, 10},
		{"claude", `{"input_tokens":100,"output_tokens":10,"cache_read_tokens":80,"cache_write_tokens":5}`, 185, 10},
	} {
		u := UsageFromResult([]byte(`{"result":`+tc.result+`}`), tc.backend)
		if u.Input.Value == nil || *u.Input.Value != tc.input || u.Output.Value == nil || *u.Output.Value != tc.output {
			t.Fatalf("%s: %+v", tc.backend, u)
		}
		total := sumUsage([]AttemptHistory{{ID: "a", RunID: "a", Usage: u}, {ID: "b", RunID: "b", Usage: u}})
		if total.Input.Value == nil || *total.Input.Value != 2*tc.input || total.Output.Value == nil || *total.Output.Value != 2*tc.output {
			t.Fatalf("sum %s: %+v", tc.backend, total)
		}
	}
}

func TestHistoryPreservesAttemptsAndRefusesIncompleteOrDuplicateTotals(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	execute(t, s, `UPDATE attempts SET run_id='run-a' WHERE id='a'`)
	if err := s.AppendEvent(ctx, "u", Event{Attempt: "a", Seq: 1, Time: "now", Kind: "result", Payload: json.RawMessage(`{"result":{"backend":"codex","input_tokens":100,"output_tokens":10,"cost_usd":0.2,"cost_is_estimate":true}}`)}); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(ctx, "u", "t")
	if err != nil {
		t.Fatal(err)
	}
	if task.AttemptCount != 1 || len(task.History.Attempts) != 1 || *task.History.Usage.Tokens.Value != 110 || task.History.Usage.Cost.Status != "estimated" {
		t.Fatalf("history %+v", task.History)
	}
	if err := s.CreateAttempt(ctx, Attempt{ID: "b", Task: "t", Actor: "u", Backend: "codex", Model: "m", Mode: "auto", Executor: "local", OwnershipGeneration: 1, State: "failed"}); err != nil {
		t.Fatal(err)
	}
	task, err = s.Task(ctx, "u", "t")
	if err != nil {
		t.Fatal(err)
	}
	if task.AttemptCount != 2 || task.History.Usage.Tokens.Value != nil || task.History.Usage.Tokens.KnownAttempts != 1 {
		t.Fatalf("partial total %+v", task.History)
	}
	execute(t, s, `UPDATE attempts SET run_id='run-a',usage_json=? WHERE id='b'`, `{"tokens":{"status":"reported","value":5},"cost":{"status":"reported","value":0.1}}`)
	task, err = s.Task(ctx, "u", "t")
	if err != nil {
		t.Fatal(err)
	}
	if task.History.Usage.Tokens.Status != "unknown" || task.History.Usage.Cost.Status != "unknown" {
		t.Fatal("counted one engine run twice")
	}
	if _, err := s.Task(ctx, "stranger", "t"); err == nil {
		t.Fatal("foreign history exposed")
	}
}

func TestUsageSumsRejectOverflow(t *testing.T) {
	n := int64(9007199254740991)
	u := AttemptUsage{Tokens: TokenUsage{Status: "reported", Value: &n}, Cost: CostUsage{Status: "reported", Value: new(float64)}}
	if got := sumUsage([]AttemptHistory{{ID: "a", RunID: "1", Usage: u}, {ID: "b", RunID: "2", Usage: u}}); got.Tokens.Value != nil {
		t.Fatal("unsafe sum", got)
	}
	c := math.MaxFloat64
	u.Cost.Value = &c
	if got := sumUsage([]AttemptHistory{{ID: "a", RunID: "1", Usage: u}, {ID: "b", RunID: "2", Usage: u}}); got.Cost.Value != nil {
		t.Fatal("infinite sum", got)
	}
}

func TestHistoryKeepsArtifactOnlyAndAmbiguousLegacyResultsUnknown(t *testing.T) {
	for _, payloads := range [][]string{
		{`{"payload_ref":"artifact","hash":"unread","size":100000}`},
		{`{"result":{"backend":"codex","input_tokens":10}}`, `{"result":{"backend":"codex","input_tokens":10}}`},
		{`{"event":{"kind":"usage","usage":{"input_tokens":10}}}`},
	} {
		s := openTestStore(t)
		seed(t, s)
		for i, payload := range payloads {
			if err := s.AppendEvent(ctx, "u", Event{Attempt: "a", Seq: int64(i + 1), Time: "now", Kind: "result", Payload: json.RawMessage(payload)}); err != nil {
				t.Fatal(err)
			}
		}
		task, err := s.Task(ctx, "u", "t")
		if err != nil {
			t.Fatal(err)
		}
		if task.History.Usage.Tokens.Value != nil || task.History.Usage.Cost.Value != nil {
			t.Fatal("invented legacy usage", task.History)
		}
	}
}

func TestHistoryCapsRowsButTotalsCoverAllDistinctAttempts(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	execute(t, s, "DELETE FROM attempts")
	for i := 0; i < 101; i++ {
		id := fmt.Sprintf("attempt-%03d", i)
		if err := s.CreateAttempt(ctx, Attempt{ID: id, Task: "t", Actor: "u", Backend: "codex", Executor: "local", State: "ended_ok", OwnershipGeneration: 1}); err != nil {
			t.Fatal(err)
		}
		execute(t, s, `UPDATE attempts SET run_id=?,usage_json=? WHERE id=?`, id, `{"tokens":{"status":"reported","value":1,"known_attempts":1},"cost":{"status":"estimated","value":0.01,"known_attempts":1}}`, id)
	}
	task, err := s.Task(ctx, "u", "t")
	if err != nil {
		t.Fatal(err)
	}
	if task.AttemptCount != 101 || !task.History.Truncated || len(task.History.Attempts) != 100 || *task.History.Usage.Tokens.Value != 101 || task.History.Attempts[0].ID != "attempt-100" {
		t.Fatalf("capped history %+v", task.History)
	}
	execute(t, s, `UPDATE attempts SET run_id=NULL WHERE id='attempt-100'`)
	task, err = s.Task(ctx, "u", "t")
	if err != nil {
		t.Fatal(err)
	}
	if task.History.Usage.Tokens.Value != nil {
		t.Fatal("summed attempts without distinct run identities")
	}
}

func TestUsageRefusesMalformedOrMismatchedResultsAndMarksMetadataEstimates(t *testing.T) {
	for _, tc := range []struct {
		name, backend, result, tokens, cost string
	}{
		{"string counter", "codex", `{"backend":"codex","input_tokens":"100"}`, "unknown", "unknown"},
		{"fractional counter", "codex", `{"backend":"codex","input_tokens":1.5}`, "unknown", "unknown"},
		{"exponent counter", "codex", `{"backend":"codex","input_tokens":1e3}`, "unknown", "unknown"},
		{"another backend's result", "codex", `{"backend":"claude","input_tokens":100,"cost_usd":0.1}`, "unknown", "unknown"},
		{"reported cost flagged as an estimate", "claude", `{"backend":"claude","input_tokens":10,"cost_usd":0.1,"cost_is_estimate":true,"usage_metadata":{"input_semantics":"exclusive_cache","status":"reported","cost_status":"reported"}}`, "reported", "estimated"},
		{"inclusive cache above input", "codex", `{"backend":"codex","input_tokens":10,"cache_read_tokens":20,"usage_metadata":{"input_semantics":"inclusive_cache","status":"reported","cost_status":"missing"}}`, "unknown", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := UsageFromResult([]byte(`{"result":`+tc.result+`}`), tc.backend)
			if u.Tokens.Status != tc.tokens || u.Cost.Status != tc.cost {
				t.Fatalf("got %+v", u)
			}
		})
	}
}

func TestUsageKeepsAnAbsentSideUnknownUnlessMetadataReportsItsZero(t *testing.T) {
	for _, backend := range []string{"claude", "codex"} {
		u := UsageFromResult([]byte(`{"result":{"backend":"`+backend+`","input_tokens":100}}`), backend)
		if u.Tokens.Value == nil || *u.Tokens.Value != 100 || u.Input.Value == nil || *u.Input.Value != 100 || u.Output != (TokenUsage{Status: "unknown"}) {
			t.Fatalf("%s input only: %+v", backend, u)
		}
		u = UsageFromResult([]byte(`{"result":{"backend":"`+backend+`","output_tokens":10}}`), backend)
		if u.Tokens.Value == nil || *u.Tokens.Value != 10 || u.Output.Value == nil || *u.Output.Value != 10 || u.Input != (TokenUsage{Status: "unknown"}) {
			t.Fatalf("%s output only: %+v", backend, u)
		}
	}
	u := UsageFromResult([]byte(`{"result":{"backend":"claude","input_tokens":100,"usage_metadata":{"input_semantics":"exclusive_cache","status":"reported"}}}`), "claude")
	if u.Output.Status != "reported" || u.Output.Value == nil || *u.Output.Value != 0 {
		t.Fatalf("a zero under metadata: %+v", u.Output)
	}
}

func TestUsageTotalsGuardEveryValueByRunIdentityAndCarryEstimates(t *testing.T) {
	n, m, c := int64(10), int64(4), 0.5
	reported := AttemptUsage{Tokens: TokenUsage{Status: "reported", Value: &n}, Input: TokenUsage{Status: "reported", Value: &n}, Output: TokenUsage{Status: "reported", Value: &m}, Cost: CostUsage{Status: "reported", Value: &c}}
	estimated := AttemptUsage{Tokens: TokenUsage{Status: "estimated", Value: &n}, Input: TokenUsage{Status: "estimated", Value: &n}, Output: TokenUsage{Status: "estimated", Value: &m}, Cost: CostUsage{Status: "estimated", Value: &c}}
	got := sumUsage([]AttemptHistory{{ID: "a", RunID: "1", Usage: reported}, {ID: "b", RunID: "2", Usage: estimated}})
	for name, v := range map[string]TokenUsage{"tokens": got.Tokens, "input": got.Input, "output": got.Output} {
		if v.Status != "estimated" || v.Value == nil {
			t.Fatalf("%s: %+v", name, v)
		}
	}
	if got.Cost.Status != "estimated" || got.Cost.Value == nil || *got.Cost.Value != 1 {
		t.Fatalf("cost: %+v", got.Cost)
	}
	for _, ids := range [][2]string{{"1", "1"}, {"1", ""}} {
		attempts := []AttemptHistory{{ID: "a", RunID: ids[0], Usage: reported}, {ID: "b", RunID: ids[1], Usage: reported}}
		got := sumUsage(attempts)
		if got.Tokens.Value != nil || got.Input.Value != nil || got.Output.Value != nil || got.Cost.Value != nil {
			t.Fatalf("run ids %q summed: %+v", ids, got)
		}
		if runIDsDistinct(attempts) {
			t.Fatalf("run ids %q read as distinct", ids)
		}
	}
	if !runIDsDistinct([]AttemptHistory{{ID: "a"}}) {
		t.Fatal("a single attempt needs no run id")
	}
}

func TestHistorySaysWhenRunIdentitiesKeepTheTotalsUnknown(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	if err := s.CreateAttempt(ctx, Attempt{ID: "b", Task: "t", Actor: "u", Backend: "codex", Executor: "local", OwnershipGeneration: 1, State: "failed"}); err != nil {
		t.Fatal(err)
	}
	usage := `{"tokens":{"status":"reported","value":5,"known_attempts":1},"cost":{"status":"reported","value":0.1,"known_attempts":1}}`
	execute(t, s, `UPDATE attempts SET run_id='same',usage_json=?`, usage)
	task, err := s.Task(ctx, "u", "t")
	if err != nil {
		t.Fatal(err)
	}
	if !task.History.RunIDsUnproven || task.History.Usage.Tokens.Value != nil {
		t.Fatalf("history %+v", task.History)
	}
	execute(t, s, `UPDATE attempts SET run_id=id`)
	if task, err = s.Task(ctx, "u", "t"); err != nil || task.History.RunIDsUnproven {
		t.Fatalf("distinct run ids flagged: %+v %v", task.History, err)
	}
}

func TestTheHistoryQueryFindsResultEventsThroughAnIndex(t *testing.T) {
	s := openTestStore(t)
	seed(t, s)
	rows, err := s.db.Query("EXPLAIN QUERY PLAN "+historyQuery, "t")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	plan := ""
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// Both reads of events, the count and the payload, must go through the index.
	reads, indexed := 0, 0
	for _, line := range strings.Split(plan, "\n") {
		if strings.HasPrefix(line, "SEARCH e ") || strings.HasPrefix(line, "SCAN e") {
			reads++
			if strings.Contains(line, "INDEX events_result ") {
				indexed++
			}
		}
	}
	if reads != 2 || indexed != 2 {
		t.Fatalf("%d of %d event reads use the result index:\n%s", indexed, reads, plan)
	}
}
