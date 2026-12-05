import * as vscode from "vscode";
import type { ChosenFolder, Project, Task } from "../../../ui/src/client/api";
import type { ShownPick } from "../../src/actionsHost";
import type { AdaExtension } from "../../src/extension";
import { taskStatus } from "../../src/follow";
import type { PanelCalls } from "./panel";

// The workspace actions in the test host, against the real adad: the panel imports the open
// folder through VS Code's quick pick, a path the page sends is refused, and the palette starts a
// task with readonly preselected, follows it to its result in the status bar, and cancels another.

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const accept = () => vscode.commands.executeCommand("workbench.action.acceptSelectedQuickOpenItem");
// Accepts a pick that offers exactly this one item.
export async function acceptOnly(pick: ShownPick, label: string): Promise<void> {
  if (pick.labels.join() !== label) throw new Error(`workspace: "${pick.title}" offered ${JSON.stringify(pick.labels)}, not only "${label}"`);
  await accept();
}

function fail(message: string): never {
  throw new Error(`workspace: ${message}`);
}

// The folder the panel imported: its handle, which takes a snapshot, and its project.
export interface Imported {
  handle: string;
  project: string;
}

export async function workspaceScenario(api: AdaExtension, { call, value, started: panelTask, open }: PanelCalls): Promise<Imported> {
  const ws = api.workspace ?? fail("the extension offers no test view of its quick picks");
  const status = () => ws.taskStatusText();
  const until = async (what: string, check: () => boolean | Promise<boolean>, ms = 30_000) => {
    for (let waited = 0; !(await check()); waited += 250) {
      if (waited > ms) fail(`${what}; the status bar says "${status()}"`);
      await delay(250);
    }
  };

  // The status bar shows this task as adad reads it now.
  const shows = (taskId: string) => async () => status() === taskStatus(await value<Task>("getTask", [taskId])).text;

  // The panel's start before this scenario is the task the status bar follows.
  await until("the status bar does not follow the panel's start", shows(panelTask));

  // The panel's task runs until it is cancelled; the palette's tasks would queue behind it.
  for (const running of (await value<Task[]>("listTasks", [])).filter((t) => ["preparing", "running", "verifying"].includes(t.state))) await value("cancel", [running.id, running.revision]);

  // Import: the page asks for a folder and VS Code's quick pick answers with the open workspace.
  const asked = call("chooseFolder", []);
  const folderPick = await ws.nextPick();
  const folder = vscode.workspace.workspaceFolders?.[0] ?? fail("no workspace folder is open");
  if (folderPick.title !== "Import a repository" || folderPick.labels.join() !== folder.name) fail(`the folder pick offered ${JSON.stringify(folderPick)}`);
  await accept();
  const chosen = await asked;
  if (!chosen.ok) fail(`chooseFolder was refused: ${JSON.stringify(chosen.error)}`);
  const { handle, path } = chosen.value as ChosenFolder;
  if (path !== folder.uri.fsPath) fail(`the chosen path is ${path}, not the workspace's ${folder.uri.fsPath}`);
  await value("inspectFolder", [handle]);
  const project = await value<Project>("importFolder", [handle, "workspace"]);
  if (!project.id) fail("the import made no project");
  // A path the page sends itself never reaches adad.
  const sent = await call("importFolder", [{ path: folder.uri.fsPath }, "sent"]);
  if (sent.ok || sent.error.code !== "path_refused") fail(`a path sent by the page answered ${JSON.stringify(sent)}`);

  // A start from the palette: readonly first and preselected; the status bar follows to the result.
  const ready = async (objective: string) => {
    const created = await value<Task>("createTask", [{ project: "project", objective }]);
    return value<Task>("ready", [created.id, created.revision]);
  };
  const paletteStart = async (task: Task) => {
    const started = vscode.commands.executeCommand("adanext.startTask");
    await acceptOnly(await ws.nextPick(), task.objective);
    const modePick = await ws.nextPick();
    if (modePick.labels[0] !== "readonly" || modePick.active.join() !== "readonly") fail(`the modes were offered as ${JSON.stringify(modePick)}`);
    // Accepted as offered, with no choice made: readonly is what VS Code holds active.
    await delay(200);
    if (modePick.activeNow().join() !== "readonly") fail(`VS Code holds ${JSON.stringify(modePick.activeNow())} active, not readonly`);
    await accept();
    await started;
    const read = await value<Task>("getTask", [task.id]);
    if (read.attempt?.mode !== "readonly") fail(`the palette started ${JSON.stringify(read.attempt)}, not readonly`);
  };

  // Cancel from the palette: the status bar follows the cancelled task to its end.
  const holding = await ready("hold until cancelled");
  await paletteStart(holding);
  await until("the held task never ran", async () => (await value<Task>("getTask", [holding.id])).state === "running");
  await until("the status bar never showed the held task running", () => status() === "$(tasklist) Ada: running");
  // Nothing else runs or verifies yet, so the cancel offers the held task alone.
  const cancelled = vscode.commands.executeCommand("adanext.cancelTask");
  await acceptOnly(await ws.nextPick(), holding.objective);
  await cancelled;
  await until("the cancelled task never ended", async () => (await value<Task>("getTask", [holding.id])).state === "canceled");
  await until("the status bar never showed the cancel", shows(holding.id));

  const finishing = await ready("complete the palette's task");
  await paletteStart(finishing);
  let final: Task = finishing;
  // An engine's success is recorded as verifying (M2), with the attempt ended.
  await until("the palette's task never finished", async () => (final = await value<Task>("getTask", [finishing.id])).attempt?.state.startsWith("ended") === true);
  const words = final.state.replace(/_/g, " ");
  await until(`the status bar never showed the result, ${words}`, () => status() === `$(tasklist) Ada: ${words}`);

  // A task the user opens in the page, here through its command palette, which reads the tasks the
  // calls above created, is the one the status bar follows.
  const opened = await ready("opened in the page");
  await open(opened.objective);
  await until("the status bar never followed the task opened in the page", () => status() === "$(tasklist) Ada: ready");
  return { handle, project: project.id };
}
