import { useEffect, useState } from "react";
import type { AdaClient, Changes, CheckResult, Task } from "../client/api";
import { Marked } from "../text/Marked";
import { UnsandboxedNotice } from "./TaskForm";
import { checkBrief, hasCommand, selection } from "./brief";

type Props = { client: Pick<AdaClient, "getTask">; visibleChanges: Changes | null; visibleChecks?: CheckResult[]; task: Task; openChecks: () => void };

function Evidence({ task, openChecks, visibleChecks, visibleChanges }: Omit<Props, "client">) {
  const result = checkBrief(task);
  const attempt = task.attempt;
  const rows = attempt?.checks ?? [];
  if (visibleChecks && JSON.stringify(visibleChecks) !== JSON.stringify(rows)) {
    return <p className="note note-warn">Checks disagree with this task read. Switch tabs and reopen Recent work to refresh.</p>;
  }
  const mismatch = visibleChanges && (visibleChanges.task !== task.id || visibleChanges.attempt !== attempt?.id ||
    visibleChanges.commit !== attempt?.tested_commit || visibleChanges.stale !== false ||
    visibleChanges.tip !== visibleChanges.commit || JSON.stringify(visibleChanges.checks ?? []) !== JSON.stringify(rows));
  const failure = rows.find(r => r.state !== "passed");
  return (
    <section className="note" aria-label="Latest attempt">
      {rows.length > 0 && !visibleChecks && <UnsandboxedNotice />}
      <p>Project <Marked text={task.project} /> · Task <Marked text={task.id} /> · Revision {task.revision}</p>
      {attempt && <p>Latest attempt <Marked text={attempt.id || "unknown"} /> · <Marked text={attempt.state} /></p>}
      {attempt?.tested_commit && <p>Tested commit <code><Marked text={attempt.tested_commit} /></code></p>}
      {result.problem !== undefined ? (
        <p className="note note-warn">{result.problem}</p>
      ) : mismatch ? (
        <p className="note note-warn">Changes disagree with this task read. Refresh the task before comparing checks.</p>
      ) : (
        <>
          <p><strong>{result.passed} passed · {result.failed} failed</strong></p>
          <p>Suggested next step · {failure
            ? failure.output_size > 0
              ? `Inspect the log for check ${failure.ord + 1} in Checks.`
              : `Inspect the recorded state and exit code for check ${failure.ord + 1} below.`
            : "Compare the Changes tab with this task’s acceptance criteria."}</p>
        </>
      )}
      {rows.length > 0 && (
        <>
          <p>Attempt failure flag · {attempt?.checks_failed ? "set" : "unset"}</p>
          {rows.map((r, i) => (
            <details key={i}>
              <summary>Check {r.ord + 1} · recorded <Marked text={r.state} /></summary>
              <p>Record <code><Marked text={r.id || "missing ID"} /></code> · Exit {r.exit_code ?? "unknown"}</p>
              <p>Tested <code><Marked text={r.tested_commit || "unknown"} /></code></p>
              <p>Bound to <code><Marked text={r.bound_commit || "no commit"} /></code> · {r.invalidated ? "invalidated" : "not invalidated"}</p>
              {r.baseline && !result.problem && !mismatch
                ? <p>New failure · {r.new_failure ? "yes" : "no"} · Baseline failure · {r.baseline_failure ? "yes" : "no"}</p>
                : <p>Baseline comparison · unknown</p>}
              <p>Baseline · {r.baseline ? <Marked text={`${r.baseline.id} · ${r.baseline.state} · Exit ${r.baseline.exit_code ?? "unknown"} · Tested ${r.baseline.tested_commit || "unknown"} · Bound to ${r.baseline.bound_commit || "no commit"}`} /> : "none recorded"}</p>
            </details>
          ))}
          {rows.every(hasCommand) && <button type="button" className="quiet" onClick={openChecks}>Open checks</button>}
        </>
      )}
    </section>
  );
}

function ReadAttempt({ client, task, openChecks, visibleChecks, visibleChanges }: Props) {
  const [record, setRecord] = useState<Task | "error" | null>(null);
  const id = task.id;
  useEffect(() => {
    let live = true;
    client.getTask(id).then(
      value => { if (live) setRecord(value); },
      () => { if (live) setRecord("error"); },
    );
    return () => { live = false; };
  }, [client, id]);
  if (record === null) return <p role="status">Reading the latest attempt…</p>;
  if (record === "error") return <p className="note note-warn">Could not read this task. Reopen Recent work to retry.</p>;
  if (selection(record) !== selection(task)) return <p className="note note-warn">Selection changed. Refresh the task before inspecting its checks.</p>;
  return <Evidence visibleChanges={visibleChanges} visibleChecks={visibleChecks} task={record} openChecks={openChecks} />;
}

export function RecentWork({ client, task, openChecks, visibleChecks, visibleChanges }: Props) {
  const [open, setOpen] = useState(false);
  const inspect = () => {
    setOpen(false);
    openChecks();
  };
  // A tip change can invalidate a result without moving the task revision.
  const evidence = open ? JSON.stringify([task.checks, task.attempt?.checks, task.attempt?.checks_failed]) : "";
  return (
    <div className="recent-work">
      <button type="button" className="quiet" aria-expanded={open} onClick={() => setOpen(!open)}>Recent work</button>
      {open && <ReadAttempt visibleChanges={visibleChanges} visibleChecks={visibleChecks} key={evidence} client={client} task={task} openChecks={inspect} />}
    </div>
  );
}
