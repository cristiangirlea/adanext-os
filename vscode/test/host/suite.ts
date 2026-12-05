import { existsSync } from "node:fs";
import path from "node:path";
import * as vscode from "vscode";
import type { AdaExtension } from "../../src/extension";
import { panelScenario } from "./panel";
import { changesScenario } from "./changes";
import { workspaceScenario } from "./workspace";

// Runs inside VS Code's extension test host, once per scenario the runner starts: it waits for the
// extension's first connection attempt and checks the status the runner expects.
export async function run(): Promise<void> {
  const expected = process.env.ADA_EXPECT;
  const extension = vscode.extensions.getExtension<AdaExtension>("adanext.ada-vscode");
  if (!extension) throw new Error("the extension is not loaded");
  const api = await extension.activate();
  const status = await api.ready;
  if (status.state !== expected) throw new Error(`expected ${expected}, the extension reports ${JSON.stringify(status)}`);
  const text = api.statusText();
  const words = { connected: "connected", notFound: "not found" }[expected as "connected" | "notFound"];
  if (!text.toLowerCase().includes(words)) throw new Error(`the status bar says "${text}", not ${words}`);
  // The runner's workspace names the real adad in .vscode/settings.json; it must be open here, so
  // a "not found" means the extension refused it rather than never saw it.
  const folder = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
  if (!folder || !existsSync(path.join(folder, ".vscode", "settings.json"))) throw new Error("the test workspace with its own coordinatorPath is not open");
  if (expected === "connected" && process.env.ADA_STARTED === "1" && !existsSync(path.join(process.env.ADANEXT_STATE_DIR!))) {
    throw new Error("adad's state directory was not made");
  }
  if (process.env.ADA_PANEL === "1") {
    const calls = await panelScenario(api);
    await changesScenario(api, calls, await workspaceScenario(api, calls));
  }
}
