import type { CheckDefinition, CheckResult, Task } from "../client/api";

type Brief = { problem: string } | { problem?: never; passed: number; failed: number };

// getTask returns the newest attempt and marks results against the branch tip.
// Compare the whole selection before showing even the supporting records.
export function selection(task: Task): string {
  return JSON.stringify([task.project, task.id, task.snapshot, task.revision, task.attempt?.id, task.attempt?.tested_commit]);
}

// Field order in a JSON object can differ across client adapters.
function definition(d: CheckDefinition): string {
  return JSON.stringify([d.name, d.argv, d.workdir, d.timeout, d.max_output_bytes, d.env]);
}

export function hasCommand(row: CheckResult): boolean {
  const argv = row.definition?.argv;
  return Array.isArray(argv) && argv.length > 0 && argv.every(arg => typeof arg === "string") && !!argv[0]?.trim();
}

export function checkBrief(task: Task): Brief {
  const attempt = task.attempt;
  if (!attempt) return { problem: "No attempt recorded for this task." };
  const rows = attempt.checks ?? [];
  if (!rows.length) return { problem: "No check results recorded for this attempt." };
  if (!task.project?.trim() || !task.id?.trim() || !attempt.id?.trim() || !attempt.tested_commit?.trim() || rows.some(r => !r.id?.trim())) {
    return { problem: "Missing project, task, attempt, commit or check ID." };
  }
  if (new Set(rows.map(r => r.id)).size !== rows.length || new Set(rows.map(r => r.ord)).size !== rows.length) {
    return { problem: "Conflicting records share a check ID or position." };
  }
  const declared = task.checks ?? [];
  if (declared.length !== rows.length) return { problem: "Missing check definitions or results." };
  if (rows.some(r => !hasCommand(r))) return { problem: "Missing check command." };
  if (rows.some(r => {
    const expected = declared[r.ord];
    return !expected || definition(expected) !== definition(r.definition);
  })) {
    return { problem: "Conflicting check definitions." };
  }
  if (rows.some(r => !["passed", "failed", "timed_out"].includes(r.state))) {
    return { problem: "Incomplete checks. Inspect the recorded states below." };
  }
  if (rows.some(r => !r.bound_commit || !r.tested_commit)) return { problem: "Missing commit evidence for a check." };
  if (rows.some(r => r.state !== "timed_out" && !Number.isInteger(r.exit_code))) return { problem: "Missing exit code for a reported pass or failure." };
  const baselines = new Map<string, string>();
  for (const { baseline: b, definition: d } of rows) {
    if (!b) continue;
    if (!b.id?.trim() || !b.tested_commit?.trim() || b.bound_commit !== b.tested_commit ||
        !b.snapshot || b.snapshot !== task.snapshot ||
        !["passed", "failed", "timed_out"].includes(b.state) ||
        (b.state !== "timed_out" && (!Number.isInteger(b.exit_code) || (b.state === "passed") !== (b.exit_code === 0)))) {
      return { problem: "Incomplete or inconsistent baseline evidence." };
    }
    // The coordinator keys a baseline by snapshot and execution semantics, excluding the label.
    const fingerprint = JSON.stringify([d.argv, d.workdir, d.timeout, d.max_output_bytes, d.env ?? [],
      b.state, b.exit_code, b.tested_commit, b.duration_ms, b.output_size, b.truncated]);
    if (baselines.has(b.id) && baselines.get(b.id) !== fingerprint) {
      return { problem: "Conflicting baseline records share an ID." };
    }
    baselines.set(b.id, fingerprint);
  }
  if (rows.some(r => r.invalidated !== false || r.bound_commit !== attempt.tested_commit || r.tested_commit !== attempt.tested_commit)) {
    return { problem: "Stale checks. These results cannot verify the current commit." };
  }

  const failed = rows.filter(r => r.state !== "passed").length;
  // adad omits checks_failed when false. It counts every non-pass, including timeouts.
  const conflict = rows.some(r => {
    if (r.state === "passed") return r.exit_code !== 0 || r.new_failure || r.baseline_failure;
    // The store classifies a failure as new unless a non-passing baseline exists.
    const prior = !!r.baseline && r.baseline.state !== "passed";
    return (r.state === "failed" && r.exit_code === 0) || r.baseline_failure !== prior || r.new_failure !== !prior;
  });
  if (!!attempt.checks_failed !== (failed > 0) || conflict) {
    return { problem: "Conflicting check states, failure flags or exit codes." };
  }
  return { passed: rows.length - failed, failed };
}
