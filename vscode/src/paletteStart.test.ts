import { afterEach, expect, it, vi } from "vitest";
import { commands } from "vscode";
import { paletteStart, workspaceScenario } from "../test/host/workspace";
import { startCommand } from "./actionsHost";

vi.mock("vscode", () => ({ commands: { executeCommand: vi.fn() } }));

afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
});

function start(read: Parameters<typeof paletteStart>[2], notice?: string, early = false) {
  vi.useFakeTimers();
  let finish: () => void;
  const command = new Promise<string | undefined>((resolve) => { finish = () => resolve(notice); });
  let accepts = 0;
  vi.mocked(commands.executeCommand).mockImplementation(async (name) => {
    if (name === "adanext.startTask") return early ? notice : command;
    if (++accepts === 2) finish();
  });
  const picks = ["task", "readonly"];
  return paletteStart({
    taskStatusText: () => "ready",
    nextPick: () => {
      if (early) return new Promise(() => {});
      const labels = [picks.shift()!];
      return Promise.resolve({ labels, active: labels, activeNow: () => labels, title: "" });
    },
  }, "task", read);
}

it.each([0, 2, 121])("accepts readonly after %i reads without an attempt", async (missing) => {
  let reads = 0;
  const result = start(async () => ++reads <= missing ? { state: "ready", attempt: null } : { state: "running", attempt: { mode: "readonly" } });
  const check = expect(result).resolves.toBeUndefined();
  await Promise.all([check, vi.runAllTimersAsync()]);
  expect(reads).toBe(missing + 1);
});

it("fails on the first wrong mode", async () => {
  const read = vi.fn(async () => ({ state: "running" as const, attempt: { mode: "auto" } }));
  const check = expect(start(read)).rejects.toThrow(/auto.*running/);
  await Promise.all([check, vi.runAllTimersAsync()]);
  expect(read).toHaveBeenCalledTimes(1);
});

it("bounds the wait and reports the last state", async () => {
  let reads = 0;
  const check = expect(start(async () => ({ state: ++reads === 1 ? "ready" : "preparing", attempt: null }))).rejects.toThrow(/no attempt.*preparing/);
  await Promise.all([check, vi.advanceTimersByTimeAsync(31_000)]);
});

it.each([true, false])("includes the command notice and state when refused (before picks: %s)", async (early) => {
  const check = expect(start(async () => ({ state: "ready", attempt: null }), "start refused", early)).rejects.toThrow(/ready.*start refused/);
  await Promise.all([check, vi.runAllTimersAsync()]);
});

it.each([true, false])("preserves the start notice when the state read fails (before picks: %s)", async (early) => {
  const result = start(async () => { throw new Error("coordinator unavailable"); }, "start refused", early);
  const check = expect(result).rejects.toThrow(/state unavailable.*coordinator unavailable.*start refused/);
  await Promise.all([check, vi.runAllTimersAsync()]);
});

it("keeps the last state when a later read fails", async () => {
  let reads = 0;
  const result = start(async () => {
    if (++reads > 1) throw new Error("coordinator unavailable");
    return { state: "preparing", attempt: null };
  });
  await Promise.all([expect(result).rejects.toThrow(/coordinator unavailable.*last task state preparing/), vi.runAllTimersAsync()]);
});

it("returns a notice only for the invocation that showed it", async () => {
  let trusted = false;
  const error = vi.fn();
  const follow = vi.fn();
  const command = startCommand({
    trusted: () => trusted, error, follow, info: vi.fn(), confirm: async () => false,
    pick: async (items) => items[0]?.value,
    call: async (method) => ({ ok: true, value: method === "listTasks" ? [{ id: "t", state: "ready" }] : null }),
  }, true);
  const notice = await command();
  expect(notice).toContain("Restricted Mode");
  expect(error).toHaveBeenCalledWith(notice);
  trusted = true;
  expect(await command()).toBeUndefined();
  expect(follow).toHaveBeenCalledWith("t");
});

it("waits for the panel task to finish canceling before the next import", async () => {
  vi.useFakeTimers();
  let polls = 0;
  let canceled = false;
  const workspace = { taskStatusText: () => "$(tasklist) Ada: running", nextPick: vi.fn() };
  const result = workspaceScenario({ workspace }, {
    started: "panel", open: vi.fn(),
    call: () => { throw new Error(polls === 3 ? "next import" : "too early"); },
    value: async <T>(method: string, args: unknown[]) => {
      expect(args[0]).toBe("panel");
      if (method === "cancel") canceled = true;
      const state = !canceled ? "running" : method === "getTask" && ++polls === 3 ? "canceled" : "cancel_requested";
      return { id: "panel", objective: "panel", state, revision: 1 } as T;
    },
  });
  await Promise.all([expect(result).rejects.toThrow("next import"), vi.runAllTimersAsync()]);
});
