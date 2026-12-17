import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import type { Changes, CheckResult, Task } from "../client/api";
import { FakeClient, makeTask } from "../test/fakeClient";
import { WorkArea } from "./WorkArea";
import { checkBrief } from "./brief";

afterEach(cleanup);

const commit = "a".repeat(40);
const pass: CheckResult = {
  id: "unit-run", ord: 0, definition: { argv: ["unit"] }, state: "passed", exit_code: 0,
  tested_commit: commit, bound_commit: commit, invalidated: false, new_failure: false,
  baseline_failure: false, output_size: 0, truncated: false, env_keys: [], duration_ms: 10,
};
const fail: CheckResult = {
  ...pass, output_size: 12, id: "lint-run", ord: 1, definition: { argv: ["lint"] }, state: "failed", exit_code: 1, new_failure: true,
};

function task(checks = [pass]): Task {
  return makeTask({
    id: "t1", state: "awaiting_review", objective: "Agent claims everything passed",
    checks: checks.map(r => r.definition),
    attempt: { id: "attempt1", state: "ended_ok", tested_commit: commit, checks, checks_failed: checks.some(r => r.state !== "passed") },
  });
}

function toggle() {
  fireEvent.click(screen.getByRole("button", { name: "Recent work" }));
}

it("reads only on demand, exposes each record and opens Checks without running anything", async () => {
  const selected = task([pass, fail]);
  const client = new FakeClient([selected]);
  client.checkResults.t1 = [pass, fail];
  render(<WorkArea client={client} task={selected} experience={false} />);
  expect(client.calls).toEqual(["changes"]);
  toggle();
  expect(await screen.findByText("1 passed · 1 failed")).toBeTruthy();
  expect(screen.getByText(/Inspect the log for check 2/)).toBeTruthy();
  expect(screen.queryByText(/Agent claims/)).toBeNull();
  for (const id of ["unit-run", "lint-run"]) {
    const record = screen.getByText(id).closest("details")!;
    fireEvent.click(record.querySelector("summary")!);
    expect(record.open).toBe(true);
    expect(record.textContent).toContain(commit);
  }
  fireEvent.click(screen.getByRole("button", { name: "Open checks" }));
  expect(await screen.findByRole("button", { name: "Show the log of lint" })).toBeTruthy();
  expect(screen.getByRole("tab", { name: /Checks/ }).getAttribute("aria-selected")).toBe("true");
  expect(client.calls).toEqual(["changes", "getTask", "getTask:t1", "checks"]);
});

it("drops a pending read across projects and rejects another revision on reopen", async () => {
  const first = task();
  const next = { ...task([pass, fail]), id: "t2", project: "other" };
  const client = new FakeClient([first, next]);
  client.hold = true;
  const area = (selected: Task) => <WorkArea client={client} task={selected} experience={false} />;
  const view = render(area(first));
  toggle();
  view.rerender(area(next));
  client.hold = false;
  toggle();
  expect(await screen.findByText("1 passed · 1 failed")).toBeTruthy();
  await act(async () => { expect(client.release()).toBe(1); });
  expect(screen.getByText("1 passed · 1 failed")).toBeTruthy();
  view.rerender(area({ ...next, revision: 2 }));
  expect(screen.queryByText("1 passed · 1 failed")).toBeNull();
  toggle();
  expect(await screen.findByText(/Selection changed/)).toBeTruthy();
});

it("reads again after restart and never falls back to a cached pass", async () => {
  const selected = task();
  const view = render(<WorkArea client={new FakeClient([selected])} task={selected} experience={false} />);
  toggle();
  expect(await screen.findByText("1 passed · 0 failed")).toBeTruthy();
  view.unmount();
  const client = new FakeClient([task([{ ...pass, invalidated: true }])]);
  render(<WorkArea client={client} task={selected} experience={false} />);
  toggle();
  expect(await screen.findByText(/Stale/)).toBeTruthy();
  expect(screen.queryByText(/Suggested next step/)).toBeNull();
  toggle();
  client.getTask = async () => { throw new Error("offline"); };
  toggle();
  expect(await screen.findByText(/Could not read/)).toBeTruthy();
});

it("withdraws a pass on a same-revision invalidation and detects a stale Checks tab", async () => {
  const selected = task();
  const client = new FakeClient([selected]);
  client.checkResults.t1 = [pass];
  const view = render(<WorkArea client={client} task={selected} experience={false} />);
  fireEvent.click(screen.getByRole("tab", { name: /Checks/ }));
  toggle();
  expect(await screen.findByText("1 passed · 0 failed")).toBeTruthy();
  const stale = task([{ ...pass, invalidated: true }]);
  client.getTask = async () => stale;
  client.checkResults.t1 = stale.attempt!.checks!;
  view.rerender(<WorkArea client={client} task={stale} experience={false} />);
  expect(screen.queryByText("1 passed · 0 failed")).toBeNull();
  expect(await screen.findByText(/Checks disagree/)).toBeTruthy();
  fireEvent.click(screen.getByRole("tab", { name: "Changes" }));
  toggle();
  expect(await screen.findByText(/Stale/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Open checks" }));
  expect(await screen.findByText(/branch changed after this check/)).toBeTruthy();
});

it.each(["click", "keyboard"])("closes old evidence on ordinary tab navigation by %s", async method => {
  const selected = task();
  const client = new FakeClient([selected]);
  client.checkResults.t1 = [{ ...pass, invalidated: true }];
  render(<WorkArea client={client} task={selected} experience={false} />);
  toggle();
  expect(await screen.findByText("1 passed · 0 failed")).toBeTruthy();
  if (method === "keyboard") fireEvent.keyDown(screen.getByRole("tab", { name: "Changes" }), { key: "ArrowRight" });
  else fireEvent.click(screen.getByRole("tab", { name: /Checks/ }));
  expect(await screen.findByText(/branch changed after this check/)).toBeTruthy();
  expect(screen.queryByText("1 passed · 0 failed")).toBeNull();
  expect(screen.queryByText(/Suggested next step/)).toBeNull();
  toggle();
  expect(await screen.findByText(/Checks disagree/)).toBeTruthy();
  expect(screen.getAllByText(/Checks are not sandboxed/)).toHaveLength(1);
});

it.each(["Changes", "Files"])("keeps arguments private and warns about host execution on %s", async tab => {
  const selected = task([{ ...pass, definition: { argv: ["unit", "private-argument-marker"] } }]);
  delete selected.attempt!.checks_failed;
  render(<WorkArea client={new FakeClient([selected])} task={selected} experience={false} />);
  fireEvent.click(screen.getByRole("tab", { name: tab }));
  toggle();
  expect(await screen.findByText("1 passed · 0 failed")).toBeTruthy();
  expect(screen.getByText(/Checks are not sandboxed/).parentElement?.textContent).toContain("with network");
  expect(document.body.textContent).not.toContain("private-argument-marker");
  fireEvent.click(screen.getByText(/Check 1 ·/));
  expect(document.body.textContent).not.toContain("private-argument-marker");
});

it("suggests the recorded state when the failure produced no log", async () => {
  const selected = task([pass, { ...fail, output_size: 0 }]);
  render(<WorkArea client={new FakeClient([selected])} task={selected} experience={false} />);
  toggle();
  expect(await screen.findByText(/state and exit code for check 2/)).toBeTruthy();
  expect(screen.queryByText(/Inspect the log/)).toBeNull();
});

it("rejects a late response from a previous opening of this task", async () => {
  const selected = task();
  const client = new FakeClient([selected]);
  client.hold = true;
  render(<WorkArea client={client} task={selected} experience={false} />);
  toggle();
  toggle();
  client.getTask = async () => task([{ ...pass, invalidated: true }]);
  toggle();
  expect(await screen.findByText(/Stale/)).toBeTruthy();
  await act(async () => { expect(client.release()).toBe(1); });
  expect(screen.queryByText("1 passed · 0 failed")).toBeNull();
});

it("requires the same snapshot and attempt even at an identical revision", async () => {
  const selected = task();
  const client = new FakeClient([selected]);
  render(<WorkArea client={client} task={selected} experience={false} />);
  for (const other of [{ ...selected, snapshot: "another" }, { ...selected, attempt: { ...selected.attempt!, id: "another" } }]) {
    client.getTask = async () => other;
    toggle();
    expect(await screen.findByText(/Selection changed/)).toBeTruthy();
    toggle();
  }
});

it("distinguishes existing failures and new ones only with consistent baseline evidence", () => {
  const baseline = { id: "baseline", snapshot: "snap", state: "passed" as const, exit_code: 0,
    tested_commit: "b".repeat(40), bound_commit: "b".repeat(40), output_size: 0, truncated: false, duration_ms: 10 };
  const failedBefore = { ...baseline, state: "failed" as const, exit_code: 1 };
  const existing = { ...fail, baseline: failedBefore, new_failure: false, baseline_failure: true };
  const withFailure = (row: CheckResult) => ({ ...task([pass, row]), snapshot: "snap" });
  expect(checkBrief(withFailure(existing))).toEqual({ passed: 1, failed: 1 });
  expect(checkBrief(withFailure({ ...fail, baseline }))).toEqual({ passed: 1, failed: 1 });
  for (const change of [{ id: "" }, { snapshot: "other" }, { bound_commit: undefined }, { bound_commit: commit }, { tested_commit: "" }, { exit_code: 0 }, { exit_code: undefined }]) {
    expect(checkBrief(withFailure({ ...existing, baseline: { ...failedBefore, ...change } })).problem).toMatch(/baseline/);
  }
  expect(checkBrief(withFailure({ ...fail, exit_code: undefined })).problem).toMatch(/Missing/);
});

it.each([undefined, commit])("withholds the verdict if the baseline is unbound or bound elsewhere (%s)", async binding => {
  const baseline = { id: "original", snapshot: "snap", state: "failed" as const, exit_code: 1,
    tested_commit: "b".repeat(40), bound_commit: binding, output_size: 0, truncated: false, duration_ms: 10 };
  const selected = { ...task([pass, { ...fail, baseline, new_failure: false, baseline_failure: true }]), snapshot: "snap" };
  render(<WorkArea client={new FakeClient([selected])} task={selected} experience={false} />);
  toggle();
  expect(await screen.findByText(/inconsistent baseline/)).toBeTruthy();
  expect(screen.queryByText(/Suggested next step/)).toBeNull();
  expect(screen.queryByText(/1 passed/)).toBeNull();
});

it("refreshes the already open Checks tab on explicit inspection", async () => {
  const selected = task();
  const client = new FakeClient([selected]);
  client.checkResults.t1 = [pass];
  render(<WorkArea client={client} task={selected} experience={false} />);
  fireEvent.click(screen.getByRole("tab", { name: /Checks/ }));
  toggle();
  expect(await screen.findByText("1 passed · 0 failed")).toBeTruthy();
  client.checkResults.t1 = [{ ...pass, invalidated: true }];
  fireEvent.click(screen.getByRole("button", { name: "Open checks" }));
  expect(await screen.findByText(/branch changed after this check/)).toBeTruthy();
  expect(screen.queryByText("1 passed · 0 failed")).toBeNull();
});

it("keeps an empty workspace idle", () => {
  const client = new FakeClient();
  render(<WorkArea client={client} task={null} experience={false} />);
  expect(screen.getByText(/Select a task/)).toBeTruthy();
  expect(screen.queryByText("Recent work")).toBeNull();
  expect(client.calls).toEqual([]);
});

it("requires complete, consistent evidence at this commit", () => {
  expect(checkBrief({ ...task(), attempt: null }).problem).toMatch(/No attempt/);
  expect(checkBrief(task([])).problem).toMatch(/No check/);
  expect(checkBrief({ ...task(), checks: [pass.definition, fail.definition] }).problem).toMatch(/Missing/);
  for (const change of [{ id: "" }, { bound_commit: undefined }, { tested_commit: undefined }]) {
    expect(checkBrief(task([{ ...pass, ...change }])).problem).toMatch(/Missing/);
  }
  for (const change of [{ tested_commit: "other" }, { bound_commit: "other" }, { invalidated: true }]) {
    expect(checkBrief(task([{ ...pass, ...change }])).problem).toMatch(/Stale/);
  }
  for (const change of [{ exit_code: 1 }, { new_failure: true }, { baseline_failure: true }]) {
    expect(checkBrief(task([{ ...pass, ...change }])).problem).toMatch(/Conflicting/);
  }
  const inconsistent = task();
  inconsistent.attempt!.checks_failed = true;
  expect(checkBrief(inconsistent).problem).toMatch(/Conflicting/);
  expect(checkBrief(task([pass, { ...fail, id: pass.id }])).problem).toMatch(/Conflicting/);
  expect(checkBrief(task([pass, { ...fail, ord: 0 }])).problem).toMatch(/Conflicting/);
  expect(checkBrief(task([{ ...pass, state: "not_run" }])).problem).toMatch(/Incomplete/);
  expect(checkBrief({ ...task(), checks: [fail.definition] }).problem).toMatch(/Conflicting/);
  expect(checkBrief(task([pass, { ...fail, new_failure: false, baseline_failure: true }])).problem).toMatch(/Conflicting/);
  expect(checkBrief(task([pass, { ...fail, new_failure: false }])).problem).toMatch(/Conflicting/);
  expect(checkBrief(task([{ ...pass, state: "timed_out", new_failure: true }]))).toEqual({ passed: 0, failed: 1 });
});

it("reports the observed failure without attributing it to the task when the baseline is missing", async () => {
  const selected = task([pass, fail]);
  render(<WorkArea client={new FakeClient([selected])} task={selected} experience={false} />);
  toggle();
  expect(await screen.findByText("1 passed · 1 failed")).toBeTruthy();
  const record = screen.getByText("lint-run").closest("details")!;
  expect(record.textContent).toContain("Baseline comparison · unknown");
  expect(record.textContent).not.toContain("New failure · yes");
});

it("allows baseline reuse only for identical execution and result evidence", () => {
  const baseline = { id: "shared", snapshot: "snap", state: "passed" as const, exit_code: 0,
    tested_commit: "b".repeat(40), bound_commit: "b".repeat(40), output_size: 0, truncated: false, duration_ms: 10 };
  const shared = { ...pass, baseline };
  const brief = (second: CheckResult) => checkBrief({ ...task([shared, second]), snapshot: "snap" });
  expect(brief({ ...fail, baseline }).problem).toMatch(/Conflicting baseline/);
  const same = { ...fail, baseline, definition: { name: "rerun", argv: ["unit"] } };
  expect(brief(same)).toEqual({ passed: 1, failed: 1 });
  expect(brief({ ...same, baseline: { ...baseline, duration_ms: 99 } }).problem).toMatch(/Conflicting baseline/);
});

function changeSet(fields: Partial<Changes>): Changes {
  return { task: "t1", attempt: "attempt1", base: "b".repeat(40), commit, tip: commit,
    stale: false, generation: 1, files: [], total: 0, files_truncated: false, bytes_truncated: false,
    total_capped: false, provider_changes: null, provider_flagged: false, checks: [pass], secrets: null, ...fields };
}

it("withdraws a displayed pass when Changes later reports a stale commit", async () => {
  const selected = task();
  const client = new FakeClient([selected]);
  let finish!: (value: Changes) => void;
  client.changes = () => new Promise(resolve => { finish = resolve; });
  render(<WorkArea client={client} task={selected} experience={false} />);
  toggle();
  expect(await screen.findByText("1 passed · 0 failed")).toBeTruthy();
  await act(async () => finish(changeSet({ stale: true, tip: "new" })));
  expect(screen.queryByText("1 passed · 0 failed")).toBeNull();
  expect(screen.queryByText(/Suggested next step/)).toBeNull();
  expect(screen.getByText(/Changes disagree/)).toBeTruthy();
});

it.each([{ stale: true }, { task: "other" }, { attempt: "other" }, { commit: "other" },
  { tip: "other" }, { checks: [{ ...pass, invalidated: true }] }])("reconciles Changes before opening the brief, case %#", async fields => {
  const selected = task();
  const client = new FakeClient([selected]);
  client.changeSets.t1 = changeSet(fields);
  render(<WorkArea client={client} task={selected} experience={false} />);
  await screen.findByText("The agent changed no files.");
  toggle();
  await screen.findByLabelText("Latest attempt");
  expect(screen.queryByText(/Suggested next step/)).toBeNull();
  expect(screen.getByText(/Changes disagree/)).toBeTruthy();
});

it("accepts matching Changes and refuses a malformed command before opening Checks", async () => {
  const selected = task();
  const client = new FakeClient([selected]);
  client.changeSets.t1 = changeSet({});
  render(<WorkArea client={client} task={selected} experience={false} />);
  await screen.findByText("The agent changed no files.");
  toggle();
  expect(await screen.findByText("1 passed · 0 failed")).toBeTruthy();
  toggle();
  client.getTask = async () => task([{ ...pass, definition: { argv: [] } }]);
  toggle();
  expect(await screen.findByText(/Missing check command/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Open checks" })).toBeNull();
});
