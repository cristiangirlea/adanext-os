import { describe, expect, it } from "vitest";
import type { BridgeResult } from "../../ui/src/client/api";
import { createPanelHandler, restrictedMethods } from "./panel";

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

  it("refuses import and start in Restricted Mode, and nothing else", async () => {
    expect([...restrictedMethods].sort()).toEqual(["chooseFolder", "importFolder", "inspectFolder", "snapshot", "start"]);
    const d = dispatcher();
    let trusted = false;
    const handle = createPanelHandler(d, caller, () => trusted);
    for (const method of restrictedMethods) {
      expect(await handle({ type: "call", id: 1, method, args: [] })).toMatchObject({ type: "result", id: 1, result: { ok: false, error: { code: "restricted_mode" } } });
    }
    expect(d.seen).toEqual([]);
    await handle({ type: "call", id: 2, method: "listTasks", args: [] });
    trusted = true;
    await handle({ type: "call", id: 3, method: "start", args: [] });
    expect(d.seen.map((s) => s.method)).toEqual(["listTasks", "start"]);
  });
});
