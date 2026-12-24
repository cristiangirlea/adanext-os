import type { Caller, Dispatcher } from "../../client-node/src/dispatcher";
import type { BridgeResult } from "../../ui/src/client/api";

// The panel's side of the webview's messages. The page posts {type: "call", id, method, args};
// the panel answers {type: "result", id, result} from the shared dispatcher, which refuses any
// method off the editor's allowlist and checks the arguments. Anything without a usable id has
// nowhere to be answered and is dropped. A page posts {type: "loaded", page} when it starts: the
// streams a page before it in the same panel opened are closed then, and page, the name it gives
// itself, is put on each answer, since it drops one named for another. {type: "opened", taskId}
// names the task the user opened, which the status bar follows, as it does a start adad accepted.

// In Restricted Mode the panel shows tasks and refuses import and anything that starts an engine
// run (package.json's untrustedWorkspaces), before the dispatcher sees it: a start, a refine
// (a new attempt) and a decision that allows a waiting start.
export const restrictedMethods: ReadonlySet<string> = new Set(["start", "refine", "chooseFolder", "inspectFolder", "importFolder", "snapshot"]);

export function restricted(method: unknown, args: unknown): boolean {
  if (typeof method !== "string") return false;
  if (method === "decide") return Array.isArray(args) && args[1] === "allow";
  return restrictedMethods.has(method);
}

export interface PanelResult {
  type: "result";
  id: number;
  result: BridgeResult<unknown>;
  page?: string;
}

function record(message: unknown): Record<string, unknown> | undefined {
  return typeof message === "object" && message !== null ? (message as Record<string, unknown>) : undefined;
}

function call(message: unknown): { id: number; method: unknown; args: unknown } | undefined {
  const m = record(message);
  if (!m || m.type !== "call" || typeof m.id !== "number" || !Number.isSafeInteger(m.id) || m.id < 1) return undefined;
  return { id: m.id, method: m.method, args: m.args };
}

export function createPanelHandler<C extends Caller>(dispatcher: Pick<Dispatcher<C>, "handle">, caller: C, trusted: () => boolean): (message: unknown) => Promise<PanelResult | undefined> {
  return async (message) => {
    const c = call(message);
    if (!c) return undefined;
    if (restricted(c.method, c.args) && !trusted()) {
      return { type: "result", id: c.id, result: { ok: false, error: { code: "restricted_mode", status: 0, message: "this workspace is in Restricted Mode: trust it to import or start work" } } };
    }
    try {
      return { type: "result", id: c.id, result: await dispatcher.handle(caller, c.method, c.args) };
    } catch {
      // Settle the page's pending call without sending exception details to the webview.
      return { type: "result", id: c.id, result: { ok: false, error: { code: "internal", status: 0, message: "Ada could not process the panel call" } } };
    }
  };
}

export interface PanelSession {
  receive(message: unknown): Promise<void>;
  // The panel closed: its streams close and answers still in flight are dropped.
  dispose(): void;
}

// One panel's session with the dispatcher: post sends to the page.
const taskId = /^[A-Za-z0-9_-]{1,128}$/;
const pageName = /^[A-Za-z0-9-]{1,64}$/;
// The status bar follows a task the page starts, refines or cancels, and reads it again after the
// page's other writes, which add no event to its attempt's stream.
const followed = new Set(["start", "refine", "cancel"]);
const writes = new Set(["ready", "accept", "decide", "addFinding"]);

export function createPanelSession<C extends Caller>(options: {
  dispatcher: Pick<Dispatcher<C>, "handle" | "drop" | "close">;
  caller: C;
  trusted: () => boolean;
  post: (message: unknown) => void;
  // The task the user opened or started in this panel.
  opened?: (taskId: string) => void;
  // A start, refine or cancel adad accepted, of this task.
  started?: (taskId: string) => void;
  // Another write adad accepted, which may have changed the followed task.
  changed?: () => void;
}): PanelSession {
  const handle = createPanelHandler(options.dispatcher, options.caller, options.trusted);
  let disposed = false;
  // Each page in the panel numbers its calls from 1: an answer goes only to the page that asked.
  let page = 0;
  // An answer posted just before a reload may reach the next page: this name tells it apart.
  let name: string | undefined;
  return {
    async receive(message) {
      if (disposed) return;
      const m = record(message);
      if (m?.type === "loaded") {
        page++;
        name = typeof m.page === "string" && pageName.test(m.page) ? m.page : undefined;
        options.dispatcher.drop(options.caller.id);
        return;
      }
      if (m?.type === "opened") {
        if (typeof m.taskId === "string" && taskId.test(m.taskId)) options.opened?.(m.taskId);
        return;
      }
      const asked = page;
      const answer = await handle(message);
      if (!answer) return;
      if (asked !== page) {
        // A subscription the page before a reload opened after it would stream to no one; its id
        // carries that page's own document id, so closing it touches no stream of the new page.
        const c = call(message);
        if (answer.result.ok && c?.method === "subscribe" && Array.isArray(c.args)) void options.dispatcher.handle(options.caller, "unsubscribe", [c.args[0]]);
        return;
      }
      if (disposed) return;
      const c = call(message);
      if (answer.result.ok && c && Array.isArray(c.args)) {
        if (followed.has(c.method as string) && typeof c.args[0] === "string") options.started?.(c.args[0]);
        else if (writes.has(c.method as string)) options.changed?.();
      }
      options.post(name === undefined ? answer : { ...answer, page: name });
    },
    dispose() {
      if (disposed) return;
      disposed = true;
      options.dispatcher.drop(options.caller.id);
      options.dispatcher.close();
    },
  };
}

// The test host's view of the panel exists only when VS Code runs the extension in its test mode.
export function offersTestView(mode: number, testMode: number): boolean {
  return mode === testMode;
}
