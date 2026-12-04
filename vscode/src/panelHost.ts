import { randomBytes, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import * as vscode from "vscode";
import { createDispatcher, editorMethods, type Caller } from "../../client-node/src/dispatcher";
import { pageHtml } from "./page";
import { createPanelHandler } from "./panel";

// "Ada: Open": the shared UI in one webview panel. The page holds no token and has no network;
// each of its calls goes through this panel's dispatcher, which has the editor's allowlist and
// adad's endpoint. Closing the panel closes its event streams; adad keeps running.

// What the test host sees of the open panel; only offered when VS Code runs the extension in
// its test mode.
export interface TestPanel {
  html: string;
  localResourceRoots: string[];
  // Posts to the page's probe and waits for the probe message that matches.
  ask(message: unknown, until: (reply: Record<string, unknown>) => boolean, timeoutMs?: number): Promise<Record<string, unknown>>;
  replies: Record<string, unknown>[];
}

export interface Panels {
  show(): Promise<void>;
  // The test host's probe and view of the panel; undefined outside the test mode.
  test?: { open(probe: string): Promise<TestPanel> };
}

export function createPanels(context: vscode.ExtensionContext, socket: () => Promise<string>): Panels {
  const ui = vscode.Uri.joinPath(context.extensionUri, "dist", "ui");
  let current: { panel: vscode.WebviewPanel; test?: TestPanel } | undefined;

  const open = async (probe?: string): Promise<{ panel: vscode.WebviewPanel; test?: TestPanel }> => {
    if (current) {
      current.panel.reveal();
      return current;
    }
    const index = await readFile(vscode.Uri.joinPath(ui, "index.html").fsPath, "utf8");
    const dispatcher = createDispatcher<Caller>({ socketPath: await socket(), allow: editorMethods });
    const panel = vscode.window.createWebviewPanel("adanext.ada", "Ada", vscode.ViewColumn.Active, {
      enableScripts: true,
      enableCommandUris: false,
      localResourceRoots: [ui],
      // A hidden webview is otherwise torn down and reloaded, which would leave its old page's
      // streams open; kept, the page also keeps the task the user had open.
      retainContextWhenHidden: true,
    });
    let disposed = false;
    const caller: Caller = {
      id: randomUUID(),
      push: (subId, message) => void panel.webview.postMessage({ type: "event", subId, message }),
      alive: () => !disposed,
    };
    const handle = createPanelHandler(dispatcher, caller, () => vscode.workspace.isTrusted);
    const replies: Record<string, unknown>[] = [];
    const waiters = new Set<(reply: Record<string, unknown>) => void>();
    const entry: { panel: vscode.WebviewPanel; test?: TestPanel } = { panel };

    panel.webview.onDidReceiveMessage(async (message: unknown) => {
      if (probe !== undefined && typeof message === "object" && message !== null && (message as { type?: unknown }).type === "probe") {
        replies.push(message as Record<string, unknown>);
        for (const waiter of [...waiters]) waiter(message as Record<string, unknown>);
        return;
      }
      const answer = await handle(message);
      if (answer && !disposed) void panel.webview.postMessage(answer);
    }, undefined, context.subscriptions);
    panel.onDidDispose(() => {
      disposed = true;
      dispatcher.drop(caller.id);
      dispatcher.close();
      if (current === entry) current = undefined;
    }, undefined, context.subscriptions);

    const html = pageHtml(index, {
      base: `${panel.webview.asWebviewUri(ui).toString()}/`,
      cspSource: panel.webview.cspSource,
      nonce: randomBytes(18).toString("base64"),
      probe,
    });
    if (probe !== undefined) {
      entry.test = {
        html,
        localResourceRoots: (panel.webview.options.localResourceRoots ?? []).map((uri) => uri.toString()),
        replies,
        ask: (message, until, timeoutMs = 20_000) =>
          new Promise((resolve, reject) => {
            const timer = setTimeout(() => {
              waiters.delete(check);
              reject(new Error(`the panel's probe did not answer ${JSON.stringify(message)}`));
            }, timeoutMs);
            const check = (reply: Record<string, unknown>) => {
              if (!until(reply)) return;
              clearTimeout(timer);
              waiters.delete(check);
              resolve(reply);
            };
            waiters.add(check);
            for (const reply of replies) check(reply);
            if (message !== undefined) void panel.webview.postMessage(message);
          }),
      };
    }
    panel.webview.html = html;
    current = entry;
    return entry;
  };

  const panels: Panels = { show: async () => { await open(); } };
  if (context.extensionMode === vscode.ExtensionMode.Test) {
    panels.test = {
      open: async (probe) => {
        current?.panel.dispose();
        const opened = await open(probe);
        return opened.test!;
      },
    };
  }
  return panels;
}
