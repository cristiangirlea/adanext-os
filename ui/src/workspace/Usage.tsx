import type { Task, UsageValue } from "../client/api";
import { Marked } from "../text/Marked";

function value(usage: UsageValue | undefined, money = false): string {
  if (!usage || usage.status === "unknown" || usage.value === undefined) return "Unknown";
  // Significant digits preserve tiny estimates instead of rounding them to $0.00.
  const n = usage.value.toLocaleString("en-US", money ? { maximumSignificantDigits: 8 } : {});
  return `${money ? "$" : ""}${n} (${usage.status})`;
}

export function Usage({ task }: { task: Task }) {
  const history = task.history;
  const count = task.attempt_count;
  return (
    <section className="usage" aria-label="Task usage">
      <h3>Task usage</h3>
      <dl className="usage-totals">
        <div><dt>Model tokens</dt><dd>{value(history?.usage.tokens)}</dd></div>
        <div><dt>Input tokens</dt><dd>{value(history?.usage.input)}</dd></div>
        <div><dt>Output tokens</dt><dd>{value(history?.usage.output)}</dd></div>
        <div><dt>Cost (USD)</dt><dd>{value(history?.usage.cost, true)}</dd></div>
      </dl>
      <p className="hint">Final engine reports across {count ?? "unknown"} recorded attempts. Input includes cached tokens once. A cost report or estimate is not a subscription invoice or plan balance.</p>
      {history ? (
        <>
          {count === 0 ? <p>No attempts recorded. Usage is unknown.</p> : <p className="hint">{history.usage.tokens.known_attempts} of {count} attempts have token totals; {history.usage.cost.known_attempts} of {count} have cost. Missing data stays unknown.</p>}
          {history.run_ids_unproven && <p className="hint">A task total needs a separate engine run id for each attempt; some attempts have none or share one, so the totals stay unknown.</p>}
          <details>
            <summary>Attempt history ({count})</summary>
            <p className="hint">Newest first. Model names below are the requested model; the provider may choose another. Activity below follows the latest attempt.</p>
            {history.truncated && <p className="note">Showing the newest 100 attempts. Task totals cover all {count} recorded attempts.</p>}
            <div className="usage-table">
              <table aria-label="Recorded attempts">
                <thead><tr><th scope="col">Attempt</th><th scope="col">Agent</th><th scope="col">Input</th><th scope="col">Output</th><th scope="col">Tokens</th><th scope="col">Cost (USD)</th></tr></thead>
                <tbody>{history.attempts.map((attempt) => (
                  <tr key={attempt.id}>
                    <th scope="row"><code><Marked text={attempt.id} /></code><br /><Marked text={attempt.state} /><br /><time dateTime={attempt.started}><Marked text={attempt.started} /></time>{attempt.ended && <><br />Ended <time dateTime={attempt.ended}><Marked text={attempt.ended} /></time></>}</th>
                    <td><Marked text={attempt.backend} /><br /><Marked text={attempt.model || "Default model"} /></td>
                    <td>{value(attempt.usage.input)}</td><td>{value(attempt.usage.output)}</td><td>{value(attempt.usage.tokens)}</td><td>{value(attempt.usage.cost, true)}</td>
                  </tr>
                ))}</tbody>
              </table>
            </div>
          </details>
        </>
      ) : <p className="hint">Usage history has not been loaded. Select the task again to refresh it.</p>}
    </section>
  );
}
