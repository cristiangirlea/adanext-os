import { afterEach, describe, expect, it, vi } from "vitest";
import type { BridgeResult, StreamMessage, Task } from "../../ui/src/client/api";
import { createDispatcher, editorMethods } from "../../client-node/src/dispatcher";
import { json, listenFake, until } from "../../client-node/src/test/fakeAdad";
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

type FailedRead = Extract<BridgeResult<unknown>, { ok: false }>;
const transient: FailedRead = { ok: false, error: { code: "coordinator_unreachable", status: 0, message: "temporary connection failure" } };

function harness() {
  const states: (Task | FailedRead)[] = [];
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
      return next ? ("ok" in next ? next : { ok: true, value: { ...next, id: args[0] } }) : { ok: false, error: { code: "not_found", status: 404, message: "no such task" } };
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

  it.each([
    transient,
    { ok: false, error: { code: "internal", status: 0, message: "read timed out" } } satisfies FailedRead,
    { ok: false, error: { code: "bad_response", status: 0, message: "read was cut short" } } satisfies FailedRead,
    { ok: false, error: { code: "busy", status: 503, message: "retry later" } } satisfies FailedRead,
  ])("recovers from $error.code on the next poll without a stream event, then stops", async (failure) => {
    vi.useFakeTimers();
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }), failure, task("verifying"), task("accepted"));
    await h.follower.follow("t1");
    await vi.advanceTimersByTimeAsync(followPollMs);
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: task unavailable");
    await vi.advanceTimersByTimeAsync(followPollMs - 1);
    expect(h.reads()).toBe(2);
    await vi.advanceTimersByTimeAsync(1);
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: verifying");
    await vi.advanceTimersByTimeAsync(followPollMs);
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: accepted");
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(4);
  });

  it.each([401, 403, 404])("stops automatic reads on a permanent %i refusal", async (status) => {
    vi.useFakeTimers();
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }), { ok: false, error: { code: "refused", status, message: "refused" } });
    await h.follower.follow("t1");
    // A stream read fails before the already armed poll fires.
    h.streams[0]!.push(event);
    await settle();
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: task unavailable");
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(2);
  });

  it.each(["switch", "dispose"])("cancels the scheduled retry when asked to %s", async (action) => {
    vi.useFakeTimers();
    const h = harness();
    h.states.push(task("running", { id: "a1", state: "running" }), transient);
    await h.follower.follow("t1");
    await vi.advanceTimersByTimeAsync(followPollMs);
    expect(vi.getTimerCount()).toBe(1);
    if (action === "switch") {
      h.states.push(task("accepted"));
      await h.follower.follow("t2");
    } else {
      h.follower.dispose();
    }
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(action === "switch" ? 3 : 2);
    expect(h.streams[0]!.closed).toBe(true);
    h.streams[0]!.push(event);
    await settle();
    expect(h.reads()).toBe(action === "switch" ? 3 : 2);
  });

  it("does not start another timer or read while the retry is in flight", async () => {
    vi.useFakeTimers();
    const h = harness();
    h.states.push(task("running"), transient, task("accepted"));
    await h.follower.follow("t1");
    await vi.advanceTimersByTimeAsync(followPollMs);
    let release = () => {};
    h.hold(new Promise<void>((resolve) => { release = resolve; }));
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(3);
    expect(vi.getTimerCount()).toBe(0);
    release();
    await settle();
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: accepted");
  });

  it.each(["internal", "bad_response", "method_refused"])("does not keep polling on repeated opaque or refused failure %s", async (code) => {
    vi.useFakeTimers();
    const h = harness();
    const failure: FailedRead = { ok: false, error: { code, status: 0, message: "no task answer" } };
    h.states.push(task("running"), failure, failure);
    await h.follower.follow("t1");
    await vi.advanceTimersByTimeAsync(followPollMs * 5);
    expect(h.reads()).toBe(code === "method_refused" ? 2 : 3);
    expect(vi.getTimerCount()).toBe(0);
  });

  it.each(["switch", "dispose"])("a transient answer arriving after %s does not arm a poll", async (action) => {
    vi.useFakeTimers();
    const h = harness();
    h.states.push(task("running"));
    await h.follower.follow("t1");
    let release = () => {};
    h.hold(new Promise<void>((resolve) => { release = resolve; }));
    h.states.push(transient, task("accepted"));
    const pending = h.follower.refresh();
    if (action === "switch") {
      const following = h.follower.follow("t2");
      release();
      await following;
    } else {
      h.follower.dispose();
      release();
    }
    await pending;
    await vi.advanceTimersByTimeAsync(followPollMs * 3);
    expect(h.reads()).toBe(action === "switch" ? 3 : 2);
    expect(h.shown).not.toContain("$(tasklist) Ada: task unavailable");
  });
  it("keeps the delayed retry after both a refresh and its coalesced read fail", async () => {
    vi.useFakeTimers();
    const h = harness();
    const failure: FailedRead = { ok: false, error: { code: "bad_response", status: 0, message: "no task answer" } };
    h.states.push(task("running"), failure, failure, task("accepted"));
    await h.follower.follow("t1");
    let release = () => {};
    h.hold(new Promise<void>((resolve) => { release = resolve; }));
    const refresh = h.follower.refresh();
    void h.follower.refresh();
    release();
    await refresh;
    expect(h.reads()).toBe(3);
    await vi.advanceTimersByTimeAsync(followPollMs);
    expect(h.shown.at(-1)).toBe("$(tasklist) Ada: accepted");
    expect(h.reads()).toBe(4);
  });

  it("recovers from a cut answer through the real dispatcher without a stream", async () => {
    let count = 0;
    const fake = await listenFake((_req, res) => {
      count++;
      if (count === 1) {
        res.writeHead(200, { "Content-Type": "application/json", "Content-Length": 1000 });
        res.end("{");
        return;
      }
      json(res, 200, task("accepted"));
    });
    const dispatch = createDispatcher({ socketPath: fake.socketPath, allow: editorMethods });
    const caller = { id: "editor", push: () => {}, alive: () => true };
    const seen: string[] = [];
    const follower = createFollower({
      call: (method, args) => dispatch.handle(caller, method, args),
      subscribe: () => { throw new Error("no task attempt means no stream"); },
      show: (status) => seen.push(status.text),
    });
    try {
      await follower.follow("t1");
      expect(seen).toEqual(["$(tasklist) Ada: task unavailable"]);
      await until(() => seen.at(-1) === "$(tasklist) Ada: accepted", "status recovery", followPollMs + 2000);
      expect(count).toBe(2);
    } finally {
      follower.dispose();
      dispatch.close();
      await fake.close();
    }
  }, 10_000);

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
