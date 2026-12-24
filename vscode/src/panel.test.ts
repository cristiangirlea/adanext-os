import { describe, expect, it } from "vitest";
import type { BridgeResult } from "../../ui/src/client/api";
import { createPanelHandler, createPanelSession, offersTestView, restricted, restrictedMethods } from "./panel";

// The panel's side of the webview's messages: a call with an integer id goes to the dispatcher
// with the panel's caller, anything else is dropped, and Restricted Mode refuses import and start
// before the dispatcher sees them.

type Seen = { caller: string; method: unknown; args: unknown };
function dispatcher() {
  const seen: Seen[] = [];
  return {
    seen,
    handle: async (caller: { id: string }, method: unknown, args: unknown): Promise<BridgeResult<unknown>> => {
      seen.push({ caller: caller.id, method, args });
      return { ok: true, value: method };
    },
  };
}
const caller = { id: "panel-1", push() {}, alive: () => true };

describe("the panel's message handler", () => {
  it("answers a rejected dispatch with the call id and a safe refusal", async () => {
    const handle = createPanelHandler({ handle: async () => { throw new Error("private details"); } }, caller, () => true);
    expect(await handle({ type: "call", id: 7, method: "files", args: ["t1", "f"] })).toEqual({
      type: "result", id: 7, result: { ok: false, error: { code: "internal", status: 0, message: "Ada could not process the panel call" } },
    });
  });

  it("answers a call with its id and the dispatcher's result", async () => {
    const d = dispatcher();
    const handle = createPanelHandler(d, caller, () => true);
    expect(await handle({ type: "call", id: 3, method: "listTasks", args: [] })).toEqual({ type: "result", id: 3, result: { ok: true, value: "listTasks" } });
    expect(d.seen).toEqual([{ caller: "panel-1", method: "listTasks", args: [] }]);
  });

  it("hands an unknown method or malformed arguments to the dispatcher, which refuses them", async () => {
    const d = dispatcher();
    const handle = createPanelHandler(d, caller, () => true);
    await handle({ type: "call", id: 1, method: 42, args: "x" });
    expect(d.seen).toEqual([{ caller: "panel-1", method: 42, args: "x" }]);
  });

  it("drops messages that are not a call with a positive integer id", async () => {
    const d = dispatcher();
    const handle = createPanelHandler(d, caller, () => true);
    for (const message of [null, "call", 7, { type: "result", id: 1 }, { type: "call", id: "1", method: "listTasks", args: [] }, { type: "call", id: 0, method: "listTasks", args: [] }, { type: "call", id: 1.5, method: "listTasks", args: [] }, { type: "call", id: Number.MAX_SAFE_INTEGER + 1, method: "listTasks", args: [] }]) {
      expect(await handle(message)).toBeUndefined();
    }
    expect(d.seen).toEqual([]);
  });

  it("refuses import and anything that starts a run in Restricted Mode, and nothing else", async () => {
    expect([...restrictedMethods].sort()).toEqual(["chooseFolder", "importFolder", "inspectFolder", "refine", "snapshot", "start"]);
    expect(restricted("decide", ["a1", "allow"])).toBe(true);
    expect(restricted("decide", ["a1", "deny"])).toBe(false);
    for (const method of ["listTasks", "getTask", "cancel", "accept", "addFinding", "subscribe", "listAccounts", 42]) expect(restricted(method, []), String(method)).toBe(false);
    const d = dispatcher();
    let trusted = false;
    const handle = createPanelHandler(d, caller, () => trusted);
    for (const method of restrictedMethods) {
      expect(await handle({ type: "call", id: 1, method, args: [] })).toMatchObject({ type: "result", id: 1, result: { ok: false, error: { code: "restricted_mode" } } });
    }
    expect(await handle({ type: "call", id: 1, method: "decide", args: ["a1", "allow"] })).toMatchObject({ result: { ok: false, error: { code: "restricted_mode" } } });
    expect(d.seen).toEqual([]);
    await handle({ type: "call", id: 2, method: "listTasks", args: [] });
    trusted = true;
    await handle({ type: "call", id: 3, method: "start", args: [] });
    expect(d.seen.map((s) => s.method)).toEqual(["listTasks", "start"]);
  });
});

function sessionDispatcher() {
  const log: string[] = [];
  let release = () => {};
  return {
    log,
    release: () => release(),
    handle: (_caller: { id: string }, method: unknown, args?: unknown): Promise<BridgeResult<unknown>> => {
      if (method === "unsubscribe") {
        log.push(`handle:unsubscribe:${String((args as unknown[])[0])}`);
        return Promise.resolve({ ok: true, value: null });
      }
      log.push(`handle:${String(method)}`);
      return new Promise((resolve) => { release = () => resolve({ ok: true, value: null }); });
    },
    drop: (id: string) => { log.push(`drop:${id}`); },
    close: () => { log.push("close"); },
  };
}

describe("a panel's session", () => {
  it("closes the streams of a page before it when a page starts in the same panel", async () => {
    const d = sessionDispatcher();
    const session = createPanelSession({ dispatcher: d, caller, trusted: () => true, post: () => {} });
    await session.receive({ type: "loaded" });
    expect(d.log).toEqual(["drop:panel-1"]);
  });

  it("closes its streams and the dispatcher when the panel closes, and drops answers still in flight", async () => {
    const d = sessionDispatcher();
    const posted: unknown[] = [];
    const session = createPanelSession({ dispatcher: d, caller, trusted: () => true, post: (m) => posted.push(m) });
    const pending = session.receive({ type: "call", id: 1, method: "listTasks", args: [] });
    session.dispose();
    session.dispose();
    d.release();
    await pending;
    await session.receive({ type: "call", id: 2, method: "listTasks", args: [] });
    expect(posted).toEqual([]);
    expect(d.log).toEqual(["handle:listTasks", "drop:panel-1", "close"]);
  });

  it("never posts an answer to a call of the page before a reload", async () => {
    const d = sessionDispatcher();
    const posted: unknown[] = [];
    const session = createPanelSession({ dispatcher: d, caller, trusted: () => true, post: (m) => posted.push(m) });
    const old = session.receive({ type: "call", id: 1, method: "listTasks", args: [] });
    const releaseOld = d.release;
    await session.receive({ type: "loaded" });
    releaseOld();
    await old;
    expect(posted).toEqual([]);
    // The new page's own call 1 is answered.
    const fresh = session.receive({ type: "call", id: 1, method: "listTasks", args: [] });
    d.release();
    await fresh;
    expect(posted).toEqual([{ type: "result", id: 1, result: { ok: true, value: null } }]);
  });

  it("names the page on each answer, so one posted just before a reload is not the next page's", async () => {
    const d = sessionDispatcher();
    const posted: unknown[] = [];
    const session = createPanelSession({ dispatcher: d, caller, trusted: () => true, post: (m) => posted.push(m) });
    const answered = async () => {
      const pending = session.receive({ type: "call", id: 1, method: "listTasks", args: [] });
      d.release();
      await pending;
      return posted.pop();
    };
    const answer = { type: "result", id: 1, result: { ok: true, value: null } };
    await session.receive({ type: "loaded", page: "old-1" });
    expect(await answered()).toEqual({ ...answer, page: "old-1" });
    await session.receive({ type: "loaded", page: "new-2" });
    expect(await answered()).toEqual({ ...answer, page: "new-2" });
    // A refusal the dispatcher never saw is named as well.
    const restrictedSession = createPanelSession({ dispatcher: d, caller, trusted: () => false, post: (m) => posted.push(m) });
    await restrictedSession.receive({ type: "loaded", page: "p" });
    await restrictedSession.receive({ type: "call", id: 1, method: "start", args: [] });
    expect(posted.pop()).toMatchObject({ page: "p", result: { ok: false, error: { code: "restricted_mode" } } });
    // A page that gives no usable name gets unnamed answers, never the name of the page before it.
    for (const page of [undefined, 7, "", "a b", "a_b", "x\n", "x".repeat(65)]) {
      await session.receive({ type: "loaded", page: "x".repeat(64) });
      await session.receive({ type: "loaded", page });
      expect(await answered(), String(page)).toEqual(answer);
    }
  });

  it("closes a stream that the page before a reload opened after the reload", async () => {
    const d = sessionDispatcher();
    const session = createPanelSession({ dispatcher: d, caller, trusted: () => true, post: () => {} });
    const old = session.receive({ type: "call", id: 1, method: "subscribe", args: ["sold-1", "a1"] });
    const releaseOld = d.release;
    await session.receive({ type: "loaded" });
    releaseOld();
    await old;
    expect(d.log).toEqual(["handle:subscribe", "drop:panel-1", "handle:unsubscribe:sold-1"]);
  });

  it("tells the extension which task the page opened, and only by a well-formed id", async () => {
    const d = sessionDispatcher();
    const opened: string[] = [];
    const session = createPanelSession({ dispatcher: d, caller, trusted: () => true, post: () => {}, opened: (id) => opened.push(id) });
    for (const message of [{ type: "opened", taskId: "t1" }, { type: "opened", taskId: "../t" }, { type: "opened", taskId: 7 }, { type: "opened" }]) await session.receive(message);
    expect(opened).toEqual(["t1"]);
    expect(d.log).toEqual([]);
  });

  it("tells the extension of a start the page made once adad accepts it", async () => {
    const started: string[] = [];
    const refusing = { handle: async (): Promise<BridgeResult<unknown>> => ({ ok: false, error: { code: "stale_revision", status: 409, message: "changed" } }), drop() {}, close() {} };
    const refused = createPanelSession({ dispatcher: refusing, caller, trusted: () => true, post: () => {}, started: (id) => started.push(id) });
    await refused.receive({ type: "call", id: 1, method: "start", args: ["t1", 1, {}] });
    expect(started).toEqual([]);
    const accepting = { handle: async (): Promise<BridgeResult<unknown>> => ({ ok: true, value: { id: "t2" } }), drop() {}, close() {} };
    const session = createPanelSession({ dispatcher: accepting, caller, trusted: () => true, post: () => {}, started: (id) => started.push(id) });
    await session.receive({ type: "call", id: 1, method: "start", args: ["t2", 1, {}] });
    await session.receive({ type: "call", id: 2, method: "ready", args: ["t3", 1] });
    expect(started).toEqual(["t2"]);
  });

  it("follows a task the page refined or cancelled, and reads the followed task again after its other writes", async () => {
    const started: string[] = [];
    let changed = 0;
    const accepting = { handle: async (): Promise<BridgeResult<unknown>> => ({ ok: true, value: {} }), drop() {}, close() {} };
    const session = createPanelSession({ dispatcher: accepting, caller, trusted: () => true, post: () => {}, started: (id) => started.push(id), changed: () => changed++ });
    await session.receive({ type: "call", id: 1, method: "refine", args: ["t4", 1, {}] });
    await session.receive({ type: "call", id: 2, method: "cancel", args: ["t5", 1] });
    expect(started).toEqual(["t4", "t5"]);
    for (const [id, method] of [[3, "accept"], [4, "decide"], [5, "ready"]] as const) await session.receive({ type: "call", id, method, args: ["x"] });
    await session.receive({ type: "call", id: 6, method: "listTasks", args: [] });
    expect(changed).toBe(3);
  });

  it("follows nothing and reads nothing again after a write adad refused", async () => {
    const started: string[] = [];
    let changed = 0;
    const refusing = { handle: async (): Promise<BridgeResult<unknown>> => ({ ok: false, error: { code: "stale_revision", status: 409, message: "changed" } }), drop() {}, close() {} };
    const session = createPanelSession({ dispatcher: refusing, caller, trusted: () => true, post: () => {}, started: (id) => started.push(id), changed: () => changed++ });
    for (const [id, method] of [[1, "refine"], [2, "cancel"], [3, "accept"], [4, "decide"]] as const) await session.receive({ type: "call", id, method, args: ["t1", 1, {}] });
    expect(started).toEqual([]);
    expect(changed).toBe(0);
  });

  it("posts the answer of an open panel", async () => {
    const d = sessionDispatcher();
    const posted: unknown[] = [];
    const session = createPanelSession({ dispatcher: d, caller, trusted: () => true, post: (m) => posted.push(m) });
    const pending = session.receive({ type: "call", id: 4, method: "listTasks", args: [] });
    d.release();
    await pending;
    expect(posted).toEqual([{ type: "result", id: 4, result: { ok: true, value: null } }]);
  });
});

describe("the test view", () => {
  it("is offered only in VS Code's test mode", () => {
    // vscode.ExtensionMode: Production 1, Development 2, Test 3.
    expect(offersTestView(3, 3)).toBe(true);
    expect(offersTestView(1, 3)).toBe(false);
    expect(offersTestView(2, 3)).toBe(false);
  });
});
