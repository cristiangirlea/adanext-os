import { afterEach, describe, expect, it, vi } from "vitest";
import type { BridgeResult, StreamMessage, Task } from "../../ui/src/client/api";
import { createFollower, followPollMs, taskStatus } from "./follow";

// The status bar's task: the one the user last started or opened in this window, read again from
// adad each time its attempt's event stream says something happened.

const task = (state: Task["state"], attempt: Task["attempt"] = null, objective = "fix the build"): Task => ({ id: "t1", project: "p", created_by: "o", objective, criteria: "", state, revision: 1, created: "", updated: "", attempt });

describe("the task's status text", () => {
  it("names the state in words, and a decision a start waits for", () => {
    expect(taskStatus(task("awaiting_review")).text).toBe("$(tasklist) Ada: awaiting review");
    expect(taskStatus(task("preparing", { id: "a1", state: "pending", decision: { required: true } as never })).text).toBe("$(tasklist) Ada: waiting for a decision");
    expect(taskStatus(task("preparing", { id: "a1", state: "pending", queue_position: 2 })).text).toBe("$(tasklist) Ada: queued (2)");
    expect(taskStatus(task("preparing", { id: "a1", state: "pending", decision: null })).text).toBe("$(tasklist) Ada: preparing");
    expect(taskStatus(task("running")).tooltip).toBe("fix the build: running. Click to open Ada.");
  });

  it("keeps a long objective short in the tooltip", () => {
    expect(taskStatus(task("running", null, "x".repeat(200))).tooltip.length).toBeLessThan(120);
  });
});

function harness() {
  const states: Task[] = [];
  const shown: string[] = [];
  const streams: { attempt: string; push: (m: StreamMessage) => void; closed: boolean }[] = [];
  let reads = 0;
  let gate: Promise<void> = Promise.resolve();
  const follower = createFollower({
    call: async (method, args): Promise<BridgeResult<unknown>> => {
      if (method !== "getTask") throw new Error(method);
      reads++;
      await gate;
      const next = states.shift();
      return next ? { ok: true, value: { ...next, id: args[0] } } : { ok: false, error: { code: "not_found", status: 404, message: "no such task" } };
    },
    subscribe: (attempt, push) => {
      const s = { attempt, push, closed: false };
      streams.push(s);
      return () => { s.closed = true; };
    },
    show: (s) => shown.push(s.text),
  });
  return { follower, states, shown, streams, reads: () => reads, hold: (p: Promise<void>) => { gate = p; } };
}

afterEach(() => {
  vi.useRealTimers();
});

const settle = async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); };
const event: StreamMessage = { type: "event", event: { seq: 1, kind: "text", payload: {} } };

describe("following a task", () => {
  it("shows the task, then reads it again on each event of its attempt", async () => {
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }), task("awaiting_review", { id: "a1", state: "succeeded" }));
    await h.follower.follow("t1");
    expect(h.shown).toEqual(["$(tasklist) Ada: running"]);
    expect(h.streams.map((s) => s.attempt)).toEqual(["a1"]);
    h.streams[0]!.push(event);
    await settle();
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: awaiting review");
    expect(h.streams).toHaveLength(1);
  });

  it("reads again when its stream reconnects, but not on a reconnecting notice", async () => {
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }), task("canceled", { id: "a1", state: "canceled" }));
    await h.follower.follow("t1");
    h.streams[0]!.push({ type: "status", status: "reconnecting" });
    await settle();
    expect(h.reads()).toBe(1);
    h.streams[0]!.push({ type: "status", status: "connected" });
    await settle();
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: canceled");
  });

  it("subscribes to a task's attempt once it has one, and to a new attempt when it changes", async () => {
    const h = harness();
    h.states.push(task("ready"));
    await h.follower.follow("t1");
    expect(h.streams).toEqual([]);
    h.states.push(task("running", { id: "a1", state: "running" }), task("running", { id: "a2", state: "running" }));
    await h.follower.follow("t1");
    expect(h.streams.map((s) => s.attempt)).toEqual(["a1"]);
    h.streams[0]!.push(event);
    await settle();
    expect(h.streams.map((s) => [s.attempt, s.closed])).toEqual([["a1", true], ["a2", false]]);
  });

  it("closes the stream of the task it followed before, and drops that task's late answer", async () => {
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }));
    await h.follower.follow("t1");
    let release = () => {};
    h.hold(new Promise((r) => { release = r; }));
    h.states.push(task("running", { id: "a1", state: "running" }, "old"), task("accepted", null, "new"));
    h.streams[0]!.push(event);
    const next = h.follower.follow("t2");
    expect(h.streams[0]!.closed).toBe(true);
    release();
    await next;
    await settle();
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: accepted");
  });

  it("reads once more after a burst of events, never once per event", async () => {
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }));
    await h.follower.follow("t1");
    let release = () => {};
    h.hold(new Promise((r) => { release = r; }));
    for (let i = 0; i < 5; i++) h.states.push(task("running", { id: "a1", state: "running" }));
    for (let i = 0; i < 5; i++) h.streams[0]!.push(event);
    release();
    await settle();
    expect(h.reads()).toBe(3);
  });

  it("reads an active task again on its own, since its last change may follow its last event", async () => {
    vi.useFakeTimers();
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }), task("verifying", { id: "a1", state: "ended_ok" }), task("accepted", { id: "a1", state: "ended_ok" }));
    await h.follower.follow("t1");
    await vi.advanceTimersByTimeAsync(followPollMs);
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: verifying");
    await vi.advanceTimersByTimeAsync(followPollMs);
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: accepted");
    // A settled task is read no more.
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(3);
  });

  it("stops reading a task once another is followed or the follower is disposed", async () => {
    vi.useFakeTimers();
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }), task("accepted"));
    await h.follower.follow("t1");
    await h.follower.follow("t2");
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(2);
    h.states.push(task("running", { id: "a1", state: "running" }));
    await h.follower.follow("t3");
    h.follower.dispose();
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(3);
  });

  it("names the task it follows, and none before the first or after it is disposed", async () => {
    const h = harness();
    expect(h.follower.followed()).toBeUndefined();
    h.states.push(task("accepted"), task("accepted"));
    await h.follower.follow("t1");
    await h.follower.follow("t2");
    expect(h.follower.followed()).toBe("t2");
    h.follower.dispose();
    expect(h.follower.followed()).toBeUndefined();
  });

  it("reads the followed task again when asked, and nothing when none is followed", async () => {
    const h = harness();
    await h.follower.refresh();
    expect(h.reads()).toBe(0);
    h.states.push(task("awaiting_review"), task("accepted"));
    await h.follower.follow("t1");
    await h.follower.refresh();
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: accepted");
  });

  it("says when the task cannot be read, and stops its stream when disposed", async () => {
    const h = harness();
    await h.follower.follow("t1");
    expect(h.shown).toEqual(["$(tasklist) Ada: task unavailable"]);
    h.states.push(task("running", { id: "a1", state: "running" }));
    await h.follower.follow("t1");
    h.follower.dispose();
    expect(h.streams[0]!.closed).toBe(true);
  });
});
