package store

import (
	"context"
	"encoding/json"
	"math"
)

// Values are absent for unknown usage. These are engine/CLI reports, never invoices.
// Integers are limited to the exact range shared with the JavaScript client.
const maxUsageTokens int64 = 1<<53 - 1
const historyLimit = 100

type TokenUsage struct {
	Status        string `json:"status"`
	Value         *int64 `json:"value,omitempty"`
	KnownAttempts int    `json:"known_attempts"`
}
type CostUsage struct {
	Status        string   `json:"status"`
	Value         *float64 `json:"value,omitempty"`
	KnownAttempts int      `json:"known_attempts"`
}
type AttemptUsage struct {
	Tokens TokenUsage `json:"tokens"`
	Input  TokenUsage `json:"input"`
	Output TokenUsage `json:"output"`
	Cost   CostUsage  `json:"cost"`
}
type AttemptHistory struct {
	ID      string       `json:"id"`
	State   string       `json:"state"`
	Backend string       `json:"backend"`
	Model   string       `json:"model"` // requested model, not a claim about the resolved model
	Started string       `json:"started"`
	Ended   string       `json:"ended,omitempty"`
	RunID   string       `json:"run_id,omitempty"`
	Usage   AttemptUsage `json:"usage"`
}
type TaskHistory struct {
	Attempts  []AttemptHistory `json:"attempts"` // newest first, at most historyLimit
	Truncated bool             `json:"truncated"`
	Usage     AttemptUsage     `json:"usage"` // all recorded attempts, including those outside the display window
	// RunIDsUnproven: the totals stay unknown because some attempts lack or share a run id.
	RunIDsUnproven bool `json:"run_ids_unproven,omitempty"`
}

// EmptyTaskHistory is the history of a task with no attempt yet, as its creation answers it.
func EmptyTaskHistory() *TaskHistory {
	return &TaskHistory{Attempts: []AttemptHistory{}, Usage: unknownUsage()}
}

func unknownUsage() AttemptUsage {
	return AttemptUsage{Tokens: TokenUsage{Status: "unknown"}, Input: TokenUsage{Status: "unknown"}, Output: TokenUsage{Status: "unknown"}, Cost: CostUsage{Status: "unknown"}}
}

// UsageFromResult projects only the pinned v1 result's run-level counters. Usage
// events are not totals (Claude's main-loop events omit subagents), so never add
// them here. Positive legacy counters are known only for the supported adapters;
// omitted/zero legacy fields do not establish a reported zero.
func UsageFromResult(line []byte, backend string) AttemptUsage {
	u := unknownUsage()
	var envelope struct {
		Result *struct {
			Backend  string  `json:"backend"`
			Input    int64   `json:"input_tokens"`
			Output   int64   `json:"output_tokens"`
			Read     int64   `json:"cache_read_tokens"`
			Write    int64   `json:"cache_write_tokens"`
			Cost     float64 `json:"cost_usd"`
			Estimate bool    `json:"cost_is_estimate"`
			Metadata *struct {
				Semantics  string `json:"input_semantics"`
				Status     string `json:"status"`
				CostStatus string `json:"cost_status"`
			} `json:"usage_metadata"`
		} `json:"result"`
	}
	if json.Unmarshal(line, &envelope) != nil || envelope.Result == nil {
		return u
	}
	r := envelope.Result
	if backend != "" && r.Backend != "" && r.Backend != backend {
		return u
	}
	if backend == "" {
		backend = r.Backend
	}
	// Refuse invalid counters together, like the pin's ValidateUsage.
	var all int64
	for _, n := range []int64{r.Input, r.Output, r.Read, r.Write} {
		if n < 0 || n > maxUsageTokens-all {
			return u
		}
		all += n
	}
	if r.Cost < 0 || math.IsNaN(r.Cost) || math.IsInf(r.Cost, 0) {
		return u
	}
	status, semantics, costStatus := "unknown", "", "unknown"
	if r.Metadata != nil {
		status, semantics, costStatus = r.Metadata.Status, r.Metadata.Semantics, r.Metadata.CostStatus
	} else if backend == "claude" || backend == "codex" {
		if all > 0 {
			status = "reported"
		}
		semantics = "exclusive_cache"
		if backend == "codex" {
			semantics = "inclusive_cache"
		}
		if r.Cost > 0 {
			costStatus = "reported"
		}
	}
	if status == "reported" || status == "estimated" {
		total := r.Input + r.Output
		switch semantics {
		case "exclusive_cache":
			total = all
		case "inclusive_cache":
			if r.Read+r.Write > r.Input {
				return u
			}
		default:
			status = "unknown"
		}
		if status != "unknown" {
			u.Tokens = TokenUsage{Status: status, Value: &total, KnownAttempts: 1}
			input := total - r.Output
			// The engine omits a zero counter, so without metadata a zero side may be a missing one.
			if r.Metadata != nil || input > 0 {
				u.Input = TokenUsage{Status: status, Value: &input, KnownAttempts: 1}
			}
			if r.Metadata != nil || r.Output > 0 {
				u.Output = TokenUsage{Status: status, Value: &r.Output, KnownAttempts: 1}
			}
		}
	}
	if costStatus == "reported" || costStatus == "estimated" {
		if r.Estimate {
			costStatus = "estimated"
		}
		u.Cost = CostUsage{Status: costStatus, Value: &r.Cost, KnownAttempts: 1}
	}
	return u
}

// RecordAttemptUsage runs in the same ownership transaction as the result event,
// before that event may be replaced with an artifact reference. No raw provider
// text, paths, final answer, or account data enter this projection.
func (tx *Tx) RecordAttemptUsage(ctx context.Context, attempt string, line []byte) error {
	var backend string
	if err := tx.QueryRowContext(ctx, "SELECT backend FROM attempts WHERE id=?", attempt).Scan(&backend); err != nil {
		return err
	}
	data, err := json.Marshal(UsageFromResult(line, backend))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE attempts SET usage_json=? WHERE id=?", string(data), attempt)
	return err
}

// runIDsDistinct says whether attempts are provably separate engine runs: a multi-attempt sum
// needs a distinct run id on each, as an older row without one may repeat another's run.
func runIDsDistinct(attempts []AttemptHistory) bool {
	if len(attempts) < 2 {
		return true
	}
	seen := map[string]bool{}
	for _, a := range attempts {
		if a.RunID == "" || seen[a.RunID] {
			return false
		}
		seen[a.RunID] = true
	}
	return true
}

func sumUsage(attempts []AttemptHistory) AttemptUsage {
	u := unknownUsage()
	if len(attempts) == 0 {
		return u
	}
	tokens, cost := int64(0), float64(0)
	tokenStatus, costStatus := "reported", "reported"
	duplicate := !runIDsDistinct(attempts)
	for _, a := range attempts {
		if a.Usage.Tokens.Value != nil {
			n := *a.Usage.Tokens.Value
			if n < 0 || n > maxUsageTokens-tokens {
				tokenStatus = "unknown"
			} else {
				tokens += n
			}
			u.Tokens.KnownAttempts++
			if a.Usage.Tokens.Status == "estimated" && tokenStatus != "unknown" {
				tokenStatus = "estimated"
			}
		}
		if a.Usage.Cost.Value != nil {
			cost += *a.Usage.Cost.Value
			u.Cost.KnownAttempts++
			if a.Usage.Cost.Status == "estimated" {
				costStatus = "estimated"
			}
		}
	}
	if !duplicate && u.Tokens.KnownAttempts == len(attempts) && tokenStatus != "unknown" {
		u.Tokens.Status, u.Tokens.Value = tokenStatus, &tokens
	}
	for _, item := range []struct {
		dest        *TokenUsage
		selectValue func(AttemptUsage) TokenUsage
	}{
		{&u.Input, func(v AttemptUsage) TokenUsage { return v.Input }},
		{&u.Output, func(v AttemptUsage) TokenUsage { return v.Output }},
	} {
		var total int64
		status := "reported"
		for _, a := range attempts {
			v := item.selectValue(a.Usage)
			if v.Value == nil || (v.Status != "reported" && v.Status != "estimated") {
				continue
			}
			item.dest.KnownAttempts++
			if *v.Value < 0 || *v.Value > maxUsageTokens-total {
				status = "unknown"
				continue
			}
			total += *v.Value
			if v.Status == "estimated" && status != "unknown" {
				status = "estimated"
			}
		}
		if !duplicate && item.dest.KnownAttempts == len(attempts) && status != "unknown" {
			item.dest.Status, item.dest.Value = status, &total
		}
	}
	if !duplicate && u.Cost.KnownAttempts == len(attempts) && !math.IsInf(cost, 0) && !math.IsNaN(cost) {
		u.Cost.Status, u.Cost.Value = costStatus, &cost
	}
	return u
}

func (s *Store) populateTaskHistory(ctx context.Context, task *Task) error {
	return populateTaskHistory(ctx, s.db, task)
}

// historyQuery reads a task's attempts, newest first, each with its projection or, for an older
// row without one, its single inline result event.
const historyQuery = `SELECT a.id,a.state,a.backend,a.model,a.started,COALESCE(a.ended,''),COALESCE(a.run_id,''),COALESCE(a.usage_json,''),
	CASE WHEN a.usage_json IS NULL AND (SELECT count(*) FROM events e WHERE e.attempt=a.id AND e.kind='result')=1
	THEN COALESCE((SELECT e.payload FROM events e WHERE e.attempt=a.id AND e.kind='result' AND length(e.payload)<=1048576),'') ELSE '' END
	FROM attempts a WHERE a.task=? ORDER BY a.rowid DESC`

func populateTaskHistory(ctx context.Context, q querier, task *Task) error {
	// One row per attempt, one final result per row. Multiple legacy result
	// events are ambiguous, so do not choose one or add them together. A legacy
	// artifact-only result remains unknown; no arbitrary Harness records are read.
	rows, err := q.QueryContext(ctx, historyQuery, task.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	all := []AttemptHistory{}
	for rows.Next() {
		var a AttemptHistory
		var projection, legacy string
		if err := rows.Scan(&a.ID, &a.State, &a.Backend, &a.Model, &a.Started, &a.Ended, &a.RunID, &projection, &legacy); err != nil {
			return err
		}
		a.Usage = unknownUsage()
		if projection != "" {
			if json.Unmarshal([]byte(projection), &a.Usage) != nil {
				a.Usage = unknownUsage()
			}
		} else {
			a.Usage = UsageFromResult([]byte(legacy), a.Backend)
		}
		all = append(all, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	task.AttemptCount = len(all)
	history := &TaskHistory{Attempts: all, Usage: sumUsage(all), RunIDsUnproven: !runIDsDistinct(all)}
	if len(all) > historyLimit {
		history.Attempts = all[:historyLimit]
		history.Truncated = true
	}
	task.History = history
	return nil
}
