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

async function waitUntil(check: () => boolean | Promise<boolean>, failure: () => string, ms = 30_000) {
  for (let waited = 0; !(await check()); waited += 250) {
    if (waited > ms) fail(failure());
    await delay(250);
  }
}

export async function paletteStart(
  ws: NonNullable<AdaExtension["workspace"]>,
  objective: string,
  readTask: () => Promise<{ state: Task["state"]; attempt: { mode?: string } | null }>,
) {
  const started = vscode.commands.executeCommand<string | undefined>("adanext.startTask");
  let state = "unavailable";
  const detail = (notice?: string) => `task state ${state}; start notice: ${notice ?? "none"}`;
  const read = async (notice?: string) => {
    try {
      const task = await readTask();
      state = task.state;
      return task;
    } catch (error) {
      fail(`task state unavailable (${String(error)}); last ${detail(notice)}`);
    }
  };
  // A refusal can finish the command before either pick opens.
  const next = async () => {
    const pick = await Promise.race([ws.nextPick(), started.then(() => undefined)]);
    if (!pick) {
      const notice = await started;
      await read(notice);
      fail(`start ended before the pick; ${detail(notice)}`);
    }
    return pick;
  };
  await acceptOnly(await next(), objective);
  const modePick = await next();
  if (modePick.labels[0] !== "readonly" || modePick.active.join() !== "readonly") fail(`the modes were offered as ${JSON.stringify(modePick)}`);
  // Accepted as offered, with no choice made: readonly is what VS Code holds active.
  await delay(200);
  if (modePick.activeNow().join() !== "readonly") fail(`VS Code holds ${JSON.stringify(modePick.activeNow())} active, not readonly`);
  await accept();
  const notice = await started;
  await waitUntil(async () => {
    const task = await read(notice);
    if (notice) fail(`start failed; ${detail(notice)}`);
    if (!task.attempt) return false;
    if (task.attempt.mode !== "readonly") fail(`the palette started ${task.attempt.mode}, not readonly; ${detail()}`);
    return true;
  }, () => `the palette recorded no attempt; ${detail()}; the status bar says "${ws.taskStatusText()}"`);
}

export async function workspaceScenario(api: Pick<AdaExtension, "workspace">, { call, value, started: panelTask, open }: PanelCalls): Promise<Imported> {
  const ws = api.workspace ?? fail("the extension offers no test view of its quick picks");
  const status = () => ws.taskStatusText();
  const until = (what: string, check: () => boolean | Promise<boolean>) =>
    waitUntil(check, () => `${what}; the status bar says "${status()}"`);

  // The status bar shows this task as adad reads it now.
  const shows = (taskId: string) => async () => status() === taskStatus(await value<Task>("getTask", [taskId])).text;

  // The panel's start before this scenario is the task the status bar follows.
  await until("the status bar does not follow the panel's start", shows(panelTask));

  // The panel's task runs until it is cancelled; the palette's tasks would queue behind it.
  const panel = await value<Task>("getTask", [panelTask]);
  if (["preparing", "running", "verifying"].includes(panel.state)) await value("cancel", [panel.id, panel.revision]);
  await until("the panel's task never ended", async () => (await value<Task>("getTask", [panelTask])).state === "canceled");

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

  // Cancel from the palette: the status bar follows the cancelled task to its end.
  const holding = await ready("hold until cancelled");
  await paletteStart(ws, holding.objective, () => value<Task>("getTask", [holding.id]));
  await until("the held task never ran", async () => (await value<Task>("getTask", [holding.id])).state === "running");
  await until("the status bar never showed the held task running", () => status() === "$(tasklist) Ada: running");
  // Nothing else runs or verifies yet, so the cancel offers the held task alone.
  const cancelled = vscode.commands.executeCommand("adanext.cancelTask");
  await acceptOnly(await ws.nextPick(), holding.objective);
  await cancelled;
  await until("the cancelled task never ended", async () => (await value<Task>("getTask", [holding.id])).state === "canceled");
  await until("the status bar never showed the cancel", shows(holding.id));

  const finishing = await ready("complete the palette's task");
  await paletteStart(ws, finishing.objective, () => value<Task>("getTask", [finishing.id]));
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
