import type { AdaClient, BridgeResult } from "../api";
import { createShellClient } from "./bridge";
import { createApi, type Ipc } from "./bridgeApi";

// The editor's adapter, in VS Code's webview and in the JetBrains plugin's panel: the page has no
// network (its policy has no connect-src) and reaches adad only through the extension. Each call is posted as
// {type: "call", id, method, args} and answered by {type: "result", id, result}; events come as
// {type: "event", subId, message}. {type: "loaded", page} first tells the panel a page started, so it
// closes the streams of a page before it; page is a name the page gives itself, and an answer that
// names another page (the one before a reload) is dropped. {type: "opened", taskId} names the task
// the user opened. The extension checks every call against its
// allowlist. VS Code gives the page acquireVsCodeApi; the plugin gives it adanextQuery, which takes
// each message as JSON, and dispatches its answers as the same message events. This is the only
// module that may name either host's API (ui/src/boundary.test.ts).

export interface WebviewHost {
  postMessage(message: unknown): void;
}

type Acquire = () => WebviewHost;
// The webview defines it as a global; read by name, it is found whether a binding or a property.
declare const acquireVsCodeApi: unknown;
declare const adanextQuery: unknown;

type Query = (query: { request: string; persistent: boolean; onSuccess: () => void; onFailure: () => void }) => void;

function acquire(): Acquire | undefined {
  if (typeof acquireVsCodeApi === "function") return acquireVsCodeApi as Acquire;
  if (typeof adanextQuery !== "function") return undefined;
  const query = adanextQuery as Query;
  // The query's own answer only says it was taken; a call's comes back as a message event.
  return () => ({ postMessage: (message) => query({ request: JSON.stringify(message), persistent: false, onSuccess: () => {}, onFailure: () => {} }) });
}

// main.tsx's choice of shell: whether this page runs in an editor's panel.
export function hasWebview(): boolean {
  return acquire() !== undefined;
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function isResult(value: unknown): value is BridgeResult<unknown> {
  if (!record(value)) return false;
  if (value.ok === true) return "value" in value;
  if (value.ok !== false || !record(value.error)) return false;
  const error = value.error;
  return typeof error.code === "string" && typeof error.status === "number" && typeof error.message === "string";
}

function webviewIpc(host: WebviewHost, target: EventTarget, page: string): Ipc {
  const pending = new Map<number, (result: BridgeResult<unknown>) => void>();
  let events: ((subId: unknown, message: unknown) => void) | undefined;
  let next = 0;

  target.addEventListener("message", (event) => {
    const data = (event as MessageEvent).data;
    if (!record(data)) return;
    if ("page" in data && data.page !== page) return;
    if (data.type === "result" && typeof data.id === "number") {
      const resolve = pending.get(data.id);
      if (!resolve) return;
      pending.delete(data.id);
      resolve(isResult(data.result) ? data.result : { ok: false, error: { code: "bad_answer", status: 0, message: "the editor sent an answer Ada cannot read" } });
    } else if (data.type === "event" && typeof data.subId === "string") {
      events?.(data.subId, data.message);
    }
  });

  return {
    invoke: (method, args) =>
      new Promise((resolve) => {
        const id = ++next;
        pending.set(id, resolve);
        host.postMessage({ type: "call", id, method, args });
      }),
    onEvent: (listener) => {
      events = listener;
    },
  };
}

// host and target are the webview's API and window; tests pass their own.
export function createWebviewClient(host?: WebviewHost, target: EventTarget = window): AdaClient {
  const webview = host ?? acquire()!();
  const page = crypto.randomUUID();
  webview.postMessage({ type: "loaded", page });
  const api = createApi(webviewIpc(webview, target, page), crypto.randomUUID());
  return {
    ...createShellClient(() => api, "editor"),
    taskOpened: (id) => {
      if (/^[A-Za-z0-9_-]{1,128}$/.test(id)) webview.postMessage({ type: "opened", taskId: id });
    },
  };
}
