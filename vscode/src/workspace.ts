import type { BridgeResult, Capabilities, ExecutionPolicy, Task } from "../../ui/src/client/api";
import { defaultPolicy } from "../../ui/src/workspace/policy";
import { restricted } from "./panel";

// The editor's workspace actions, apart from VS Code's API so they are tested on their own: the
// folder an import takes, and starting, cancelling and following a task from the command palette.

export interface WorkspaceFolderLike {
  name: string;
  uri: { scheme: string; authority: string; fsPath: string };
}

export interface PickItem<T> {
  label: string;
  description?: string;
  detail?: string;
  value: T;
}

// A quick pick of items; active is the index preselected, none when undefined.
export type Pick = <T>(items: PickItem<T>[], options: { title: string; placeholder: string; active?: number }) => Promise<T | undefined>;

// A path enters only here (decisions log, 2026-10-20): one of the workspace's own folders, picked
// in VS Code. A remote or virtual folder is not on this machine's disk for adad to read.
export async function chooseWorkspaceFolder(folders: readonly WorkspaceFolderLike[] | undefined, pick: Pick, warn: (message: string) => void): Promise<string | null> {
  if (!folders || folders.length === 0) {
    warn("Open a folder in VS Code first: Ada imports a folder of this workspace.");
    return null;
  }
  // A file URI with an authority is a network share, which adad refuses as a local path.
  const local = folders.filter((f) => f.uri.scheme === "file" && f.uri.authority === "");
  if (local.length === 0) {
    warn("Ada imports only folders on this computer's own disks: this workspace's folders are remote, virtual or network shares.");
    return null;
  }
  const chosen = await pick(local.map((f) => ({ label: f.name, description: f.uri.fsPath, value: f.uri.fsPath })), { title: "Import a repository", placeholder: "The workspace folder Ada imports", active: 0 });
  return chosen ?? null;
}

type Mode = ExecutionPolicy["mode"];
const modeWords: Record<Mode, string> = {
  readonly: "The agent reads and answers; it changes no file.",
  auto: "The agent edits in Ada's worktree and asks before anything else.",
  yolo: "No prompts and no read-only boundary: the agent runs any tool as you on this computer.",
};

// Readonly first and preselected, yolo last and never preselected (decisions log, 2026-10-20);
// only the modes the backend a start would use offers, or all three when that is not known.
export function modeChoices(matrix: Capabilities | null): { items: PickItem<Mode>[]; active: number | undefined } {
  const backend = matrix?.backends.find((b) => b.backend === defaultPolicy(matrix).backend);
  const offered = (mode: Mode) => !backend || backend.modes.length === 0 || backend.modes.some((m) => m.mode === mode && m.offered);
  const items = (["readonly", "auto", "yolo"] as const).filter(offered).map((mode) => ({ label: mode, detail: modeWords[mode], value: mode }));
  return { items, active: items[0]?.value === "readonly" ? 0 : undefined };
}

function cancellable(task: Task): boolean {
  return task.state === "running" || task.state === "verifying" || task.attempt?.state === "pending";
}

export interface Actions {
  call: (method: string, args: unknown[]) => Promise<BridgeResult<unknown>>;
  pick: Pick;
  trusted: () => boolean;
  info: (message: string) => void;
  error: (message: string) => void;
  follow: (taskId: string) => void;
  // A modal question with one button that goes ahead; true only when it was pressed.
  confirm: (message: string, button: string) => Promise<boolean>;
}

const taskItem = (task: Task): PickItem<Task> => ({ label: task.objective, description: task.state.replace(/_/g, " "), value: task });

async function tasks(a: Actions): Promise<Task[] | undefined> {
  const listed = await a.call("listTasks", []);
  if (!listed.ok) {
    a.error(`Ada could not list the tasks: ${listed.error.message}`);
    return undefined;
  }
  return listed.value as Task[];
}

export async function startTask(a: Actions): Promise<void> {
  if (restricted("start", []) && !a.trusted()) {
    a.error("This workspace is in Restricted Mode: trust it to start a task.");
    return;
  }
  const all = await tasks(a);
  if (!all) return;
  const ready = all.filter((t) => t.state === "ready");
  if (ready.length === 0) {
    a.info("No task is ready to start: create one or mark it ready in Ada's panel.");
    return;
  }
  const task = await a.pick(ready.map(taskItem), { title: "Start a task", placeholder: "The task to start" });
  if (!task) return;
  const read = await a.call("capabilities", []);
  const matrix = read.ok ? (read.value as Capabilities) : null;
  const choice = modeChoices(matrix);
  const mode = await a.pick(choice.items, { title: `Start "${task.objective}"`, placeholder: "How much the agent may do", active: choice.active });
  if (!mode) return;
  // A pick may land on yolo by the keyboard alone; it starts only on a second, explicit yes.
  if (mode === "yolo" && !(await a.confirm(`Start "${task.objective}" with yolo? ${modeWords.yolo}`, "Start with yolo"))) return;
  const policy: ExecutionPolicy = { ...defaultPolicy(matrix), mode };
  const started = await a.call("start", [task.id, task.revision, policy]);
  if (!started.ok) {
    a.error(`Ada could not start the task: ${started.error.message}`);
    return;
  }
  a.follow(task.id);
}

export async function cancelTask(a: Actions): Promise<void> {
  const all = await tasks(a);
  if (!all) return;
  const running = all.filter(cancellable);
  if (running.length === 0) {
    a.info("No task is running or waiting to start.");
    return;
  }
  const task = await a.pick(running.map(taskItem), { title: "Cancel a task", placeholder: "The task to cancel" });
  if (!task) return;
  const canceled = await a.call("cancel", [task.id, task.revision]);
  if (!canceled.ok) {
    a.error(`Ada could not cancel the task: ${canceled.error.message}`);
    return;
  }
  a.follow(task.id);
}

export async function followTask(a: Actions): Promise<void> {
  const all = await tasks(a);
  if (!all) return;
  if (all.length === 0) {
    a.info("There is no task yet: create one in Ada's panel.");
    return;
  }
  const task = await a.pick(all.map(taskItem), { title: "Follow a task", placeholder: "The task the status bar follows" });
  if (task) a.follow(task.id);
}
