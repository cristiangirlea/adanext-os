import os from "node:os";
import * as vscode from "vscode";
import { coordinatorConfig, coordinatorLocation, currentSID, endpoint, findOrStart, probeCoordinator } from "../../client-node/src/adad";
import { connect, type Status } from "./connect";
import { createWorkspaceActions, type WorkspaceActions } from "./actionsHost";
import { createController, statusTexts, userValue } from "./controller";
import { offersTestView } from "./panel";
import { createPanels, type Panels } from "./panelHost";
import { coordinatorBinary } from "./resolve";

export interface AdaExtension {
  // The first connection attempt's outcome.
  ready: Promise<Status>;
  status(): Status;
  statusText(): string;
  // The panel's test view; only in VS Code's test mode.
  panels?: Panels["test"];
  // The quick picks and the status bar's task; only in VS Code's test mode.
  workspace?: WorkspaceActions["test"];
}

export function activate(context: vscode.ExtensionContext): AdaExtension {
  const item = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 0);
  context.subscriptions.push(item);
  const show = (next: Status) => {
    item.text = statusTexts[next.state];
    item.tooltip = next.state === "notFound" || next.state === "failed" ? next.reason : next.state === "connected" ? "Connected to adad" : "Starting adad";
    item.command = next.state === "notFound" ? { title: "Open the setting", command: "workbench.action.openSettings", arguments: ["adanext.coordinatorPath"] } : "adanext.connect";
    item.show();
  };

  const socket = async () => endpoint(coordinatorLocation(process.env, os.homedir()), process.platform, process.platform === "win32" ? await currentSID() : undefined);
  const workspace = createWorkspaceActions(context, socket, offersTestView(context.extensionMode, vscode.ExtensionMode.Test));
  const panels = createPanels(context, socket, workspace);
  const controller = createController((report) => connect({
    socket,
    running: (socket) => probeCoordinator(socket),
    // The user's own value only: a workspace or remote host never names the program started here.
    binary: () => coordinatorBinary(userValue(vscode.workspace.getConfiguration("adanext").inspect<string>("coordinatorPath")), process.env),
    start: (binary, socket) => findOrStart(coordinatorConfig(process.env, binary, os.homedir()), socket),
  }, report), show);

  context.subscriptions.push(
    vscode.commands.registerCommand("adanext.connect", () => controller.run()),
    vscode.commands.registerCommand("adanext.open", () =>
      panels.show().catch((error: unknown) => {
        void vscode.window.showErrorMessage(`Ada could not open: ${error instanceof Error ? error.message : String(error)}`);
      })),
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration("adanext.coordinatorPath")) controller.settingChanged();
    }),
  );
  show(controller.status());
  return { ready: controller.run(), status: controller.status, statusText: () => item.text, panels: panels.test, workspace: workspace.test };
}

// adad keeps running when the editor closes; only the desktop's quit stops it.
export function deactivate(): void {}
