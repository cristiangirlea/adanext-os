import { randomUUID } from "node:crypto";
import * as vscode from "vscode";
import type { StreamMessage } from "../../ui/src/client/api";
import { createDispatcher, editorMethods, type Caller, type Dispatcher } from "../../client-node/src/dispatcher";
import { createContents, showChanges, type ChangesActions } from "./changes";
import { openChanges, registerChanges, withProgress } from "./changesHost";
import { createFollower, type Follower } from "./follow";
import { cancelTask, chooseWorkspaceFolder, followTask, startTask, type Actions, type Pick } from "./workspace";

// The workspace actions in VS Code: the quick picks, the status bar's task, the palette's
// commands and a task's changes in the diff view, which reach adad through a dispatcher of the extension's own with the editor's
// allowlist, as the panel's calls do.

// What the test host sees of a quick pick as it opens; only offered in VS Code's test mode.
export interface ShownPick {
  title: string;
  labels: string[];
  active: string[];
  // The labels of the items active now.
  activeNow(): string[];
}

export interface WorkspaceActions {
  follower: Follower;
  // The panel's folder chooser: one of the workspace's own local folders, or null.
  chooseFolder(): Promise<string | null>;
  test?: { taskStatusText(): string; nextPick(): Promise<ShownPick> };
}

// Return only this invocation's error notice to the test host.
export function startCommand(actions: Actions, testMode: boolean) {
  if (!testMode) return () => startTask(actions);
  return async () => {
    let notice: string | undefined;
    await startTask({ ...actions, error: (message) => { notice = message; actions.error(message); } });
    return notice;
  };
}

export function createWorkspaceActions(context: vscode.ExtensionContext, socket: () => Promise<string>, testMode: boolean): WorkspaceActions {
  const shown: ShownPick[] = [];
  const waiting: ((pick: ShownPick) => void)[] = [];

  const pick: Pick = (items, options) =>
    new Promise((resolve) => {
      const qp = vscode.window.createQuickPick<vscode.QuickPickItem & { index: number }>();
      qp.title = options.title;
      qp.placeholder = options.placeholder;
      qp.items = items.map((item, index) => ({ label: item.label, description: item.description, detail: item.detail, index }));
      let settled = false;
      qp.onDidAccept(() => {
        const chosen = qp.selectedItems[0] ?? qp.activeItems[0];
        settled = true;
        resolve(chosen ? items[chosen.index]!.value : undefined);
        qp.hide();
      });
      qp.onDidHide(() => {
        if (!settled) resolve(undefined);
        qp.dispose();
      });
      qp.show();
      qp.activeItems = options.active === undefined ? [] : [qp.items[options.active]!];
      if (testMode) {
        const view: ShownPick = {
          title: options.title,
          labels: qp.items.map((i) => i.label),
          active: qp.activeItems.map((i) => i.label),
          activeNow: () => qp.activeItems.map((i) => i.label),
        };
        const waiter = waiting.shift();
        if (waiter) waiter(view);
        else shown.push(view);
      }
    });

  // The extension's own caller: its streams feed the status bar's task.
  const listeners = new Map<string, (message: StreamMessage) => void>();
  const caller: Caller = { id: `extension-${randomUUID()}`, push: (subId, message) => listeners.get(subId)?.(message), alive: () => true };
  let dispatcher: Promise<Dispatcher<Caller>> | undefined;
  const own = () => {
    dispatcher ??= socket().then(
      (socketPath) => createDispatcher<Caller>({ socketPath, allow: editorMethods }),
      (error: unknown) => {
        dispatcher = undefined;
        throw error;
      },
    );
    return dispatcher;
  };
  context.subscriptions.push({ dispose: () => void dispatcher?.then((d) => d.close(), () => {}) });
  const call = async (method: string, args: unknown[]) => {
    try {
      return await (await own()).handle(caller, method, args);
    } catch (error) {
      return { ok: false as const, error: { code: "coordinator_unreachable", status: 0, message: error instanceof Error ? error.message : String(error) } };
    }
  };

  const item = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, -1);
  item.command = "adanext.open";
  context.subscriptions.push(item);
  let subs = 0;
  const follower = createFollower({
    call,
    subscribe: (attemptId, push) => {
      const subId = `follow-${++subs}`;
      listeners.set(subId, push);
      let closed = false;
      const opened = call("subscribe", [subId, attemptId]);
      return () => {
        if (closed) return;
        closed = true;
        listeners.delete(subId);
        void opened.then((result) => {
          if (result.ok) void call("unsubscribe", [subId]);
        });
      };
    },
    show: (status) => {
      item.text = status.text;
      item.tooltip = status.tooltip;
      item.show();
    },
  });
  context.subscriptions.push({ dispose: () => follower.dispose() });

  const actions: Actions = {
    call,
    pick,
    trusted: () => vscode.workspace.isTrusted,
    info: (message) => void vscode.window.showInformationMessage(message),
    error: (message) => void vscode.window.showErrorMessage(message),
    follow: (taskId) => void follower.follow(taskId),
    confirm: async (message, button) => (await vscode.window.showWarningMessage(message, { modal: true }, button)) === button,
  };
  const contents = createContents(call);
  const changes: ChangesActions = { call, contents, pick, info: actions.info, error: actions.error, followed: () => follower.followed(), open: openChanges, progress: withProgress };
  context.subscriptions.push(
    registerChanges(contents),
    vscode.commands.registerCommand("adanext.startTask", startCommand(actions, testMode)),
    vscode.commands.registerCommand("adanext.cancelTask", () => cancelTask(actions)),
    vscode.commands.registerCommand("adanext.followTask", () => followTask(actions)),
    vscode.commands.registerCommand("adanext.showChanges", () => showChanges(changes)),
  );

  const result: WorkspaceActions = {
    follower,
    chooseFolder: () => chooseWorkspaceFolder(vscode.workspace.workspaceFolders, pick, (message) => void vscode.window.showWarningMessage(message)),
  };
  if (testMode) {
    result.test = {
      taskStatusText: () => item.text,
      nextPick: () => {
        const view = shown.shift();
        return view ? Promise.resolve(view) : new Promise((resolve) => waiting.push(resolve));
      },
    };
  }
  return result;
}
