import type { Caller, Dispatcher } from "../../client-node/src/dispatcher";
import type { BridgeResult } from "../../ui/src/client/api";

// The panel's side of the webview's messages. The page posts {type: "call", id, method, args};
// the panel answers {type: "result", id, result} from the shared dispatcher, which refuses any
// method off the editor's allowlist and checks the arguments. Anything without a usable id has
// nowhere to be answered and is dropped.

// In Restricted Mode the panel shows tasks and refuses import and start (package.json's
// untrustedWorkspaces), before the dispatcher sees them.
export const restrictedMethods: ReadonlySet<string> = new Set(["start", "chooseFolder", "inspectFolder", "importFolder", "snapshot"]);

export interface PanelResult {
  type: "result";
  id: number;
  result: BridgeResult<unknown>;
}

function call(message: unknown): { id: number; method: unknown; args: unknown } | undefined {
  if (typeof message !== "object" || message === null) return undefined;
  const m = message as Record<string, unknown>;
  if (m.type !== "call" || typeof m.id !== "number" || !Number.isSafeInteger(m.id) || m.id < 1) return undefined;
  return { id: m.id, method: m.method, args: m.args };
}

export function createPanelHandler<C extends Caller>(dispatcher: Pick<Dispatcher<C>, "handle">, caller: C, trusted: () => boolean): (message: unknown) => Promise<PanelResult | undefined> {
  return async (message) => {
    const c = call(message);
    if (!c) return undefined;
    if (typeof c.method === "string" && restrictedMethods.has(c.method) && !trusted()) {
      return { type: "result", id: c.id, result: { ok: false, error: { code: "restricted_mode", status: 0, message: "this workspace is in Restricted Mode: trust it to import or start" } } };
    }
    return { type: "result", id: c.id, result: await dispatcher.handle(caller, c.method, c.args) };
  };
}
