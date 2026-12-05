import * as vscode from "vscode";
import type { BridgeResult, Capabilities, Task } from "../../../ui/src/client/api";
import type { AdaExtension } from "../../src/extension";
import { probeSource } from "./probe";

// "Ada: Open" in the test host, against the real adad: the page loads under the editor's policy
// with its fonts and theme, calls cross the webview to adad and back, events arrive, a pending
// decision is allowed by its actor, and what the editor does not offer is refused before adad.

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

function fail(message: string): never {
  throw new Error(`panel: ${message}`);
}

export interface PanelCalls {
  call(method: string, args: unknown[]): Promise<BridgeResult<unknown>>;
  value<T>(method: string, args: unknown[]): Promise<T>;
  // The task the panel started.
  started: string;
  // Reloads the page and waits for it to render again.
  reload(): Promise<void>;
  // Clicks the task with this objective in the page's list.
  open(objective: string): Promise<void>;
}

export async function panelScenario(api: AdaExtension): Promise<PanelCalls> {
  if (!api.panels) fail("the extension offers no test view in the test mode");
  // "Ada: Open" twice at once gives one panel.
  await Promise.all([vscode.commands.executeCommand("adanext.open"), vscode.commands.executeCommand("adanext.open")]);
  // The host hears of new tabs a moment after they open; a second panel would show by then too.
  const adaTabs = () => vscode.window.tabGroups.all.flatMap((group) => group.tabs).filter((tab) => tab.input instanceof vscode.TabInputWebview && tab.input.viewType.endsWith("adanext.ada"));
  for (let i = 0; i < 20 && adaTabs().length === 0; i++) await delay(250);
  await delay(1000);
  if (adaTabs().length !== 1) fail(`two quick opens made ${adaTabs().length} panels`);
  const view = await api.panels.open(probeSource);

  const csp = /http-equiv="Content-Security-Policy" content="([^"]*)"/.exec(view.html)?.[1] ?? fail("the page has no policy");
  for (const part of ["default-src 'none'", "script-src 'nonce-", "form-action 'none'", "object-src 'none'"]) {
    if (!csp.includes(part)) fail(`the policy lacks ${part}: ${csp}`);
  }
  if (csp.includes("connect-src") || csp.includes("unsafe")) fail(`the policy allows too much: ${csp}`);
  if (view.localResourceRoots.length !== 1 || !view.localResourceRoots[0]!.endsWith("/dist/ui")) fail(`localResourceRoots is ${JSON.stringify(view.localResourceRoots)}`);
  if (!/<base href="[^"]+\/dist\/ui\/">/.test(view.html)) fail("the page has no base at the bundle");

  await view.ask(undefined, (r) => r.kind === "loaded");
  let ref = 0;
  // The app renders once its first reads answer; its fonts and theme are then in use.
  const rendered = async (): Promise<Record<string, unknown>> => {
    let state: Record<string, unknown> = {};
    for (let i = 0; i < 40 && state.rendered !== true; i++) {
      const asked = ++ref;
      state = await view.ask({ type: "probe-state", ref: asked }, (r) => r.kind === "state" && r.ref === asked);
      if (state.rendered !== true) await delay(500);
    }
    if (state.rendered !== true) fail(`the app never rendered: ${JSON.stringify(state)}`);
    return state;
  };
  const state = await rendered();
  if (state.theme !== "light") fail(`the theme script did not run: ${JSON.stringify(state)}`);
  const fonts = state.fonts as number[];
  if (!(fonts[0]! > 0 && fonts[1]! > 0)) fail(`the bundled fonts did not load: ${JSON.stringify(state)}`);
  if ((state.violations as string[]).length) fail(`the page broke its policy: ${JSON.stringify(state.violations)}`);

  const call = async (method: string, args: unknown[]): Promise<BridgeResult<unknown>> => {
    const asked = ++ref;
    const reply = await view.ask({ type: "probe-call", ref: asked, method, args }, (r) => r.kind === "result" && r.ref === asked);
    return reply.result as BridgeResult<unknown>;
  };
  const value = async <T>(method: string, args: unknown[]): Promise<T> => {
    const result = await call(method, args);
    if (!result.ok) fail(`${method} was refused: ${JSON.stringify(result.error)}`);
    return result.value as T;
  };

  // A call reaches adad and answers, from the page's own channel.
  const before = await value<Task[]>("listTasks", []);
  const capabilities = await value<Capabilities>("capabilities", []);
  const backend = capabilities.backends[0]?.backend ?? fail("the fake engine offers no backend");

  // A start above the project's default waits for its actor, who allows it from the panel.
  const created = await value<Task>("createTask", [{ project: "project", objective: "needs a decision" }]);
  const ready = await value<Task>("ready", [created.id, created.revision]);
  const started = await value<Task & { attempt_id: string }>("start", [ready.id, ready.revision, { backend, model: "", effort: "", mode: "auto" }]);
  let task = await value<Task>("getTask", [started.id]);
  if (task.attempt?.state !== "pending") fail(`the start did not wait for a decision: ${JSON.stringify(task.attempt)}`);
  await value("decide", [started.attempt_id, "allow"]);
  for (let i = 0; i < 40 && task.attempt?.state === "pending"; i++) {
    await delay(250);
    task = await value<Task>("getTask", [started.id]);
  }
  if (task.attempt?.state === "pending") fail("the allowed attempt stayed pending");
  if ((await value<Task[]>("listTasks", [])).length !== before.length + 1) fail("the task list did not grow by the created task");

  // Its events arrive at the page.
  await value("subscribe", ["probe-1", started.attempt_id]);
  await view.ask(undefined, (r) => r.kind === "event" && r.subId === "probe-1" && (r.message as { type?: string }).type === "event", 30_000);
  await value("unsubscribe", ["probe-1"]);

  // Refused on the extension's side: none of these reach adad, which still runs after stop.
  const refusals: [string, unknown[], string][] = [
    ["noSuchMethod", [], "malformed_call"],
    ["getTask", [42], "malformed_call"],
    ["stop", [0], "method_refused"],
    ["finishQuit", [], "method_refused"],
    ["stopCounts", [], "method_refused"],
    ["importRoots", [], "method_refused"],
    ["setDefaultMode", ["project", "auto"], "method_refused"],
    ["createAccount", [{ name: "sam" }], "method_refused"],
    ["listSessions", [], "method_refused"],
    ["listener", [], "method_refused"],
    ["installDnsToken", ["0123456789abcdef0123456789abcdef"], "method_refused"],
  ];
  for (const [method, args, code] of refusals) {
    const result = await call(method, args);
    if (result.ok || result.error.code !== code) fail(`${method} answered ${JSON.stringify(result)}, not ${code}`);
  }
  await value("listTasks", []);
  const reload = async () => {
    const loads = view.replies.filter((r) => r.kind === "loaded").length;
    await view.ask({ type: "probe-reload" }, () => view.replies.filter((r) => r.kind === "loaded").length > loads);
    await rendered();
  };
  const open = async (objective: string) => {
    const asked = ++ref;
    const reply = await view.ask({ type: "probe-open", ref: asked, text: objective }, (r) => r.kind === "opened" && r.ref === asked);
    if (reply.found !== 1) fail(`the page lists ${String(reply.found)} tasks named "${objective}"`);
  };
  return { call, value, started: started.id, reload, open };
}
