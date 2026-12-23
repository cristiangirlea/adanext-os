import type { BridgeResult, ChangedFile, Changes, FileView, Task } from "../../ui/src/client/api";
import type { Pick } from "./workspace";

// A task's changes in VS Code's own diff view, apart from VS Code's API so they are tested on
// their own. Both sides are read from Ada's clone through adad, never from the checkout: the base
// at the imported-changes commit, the other at the agent-changes commit.

export const changesScheme = "ada-changes";

// One side of a file's diff; "none" is the empty side of an added or deleted file. A side names
// the commit it must be read at, so a read that answers another commit is refused.
export interface Side {
  task: string;
  at: "base" | "agent" | "none";
  commit: string;
  path: string;
  // A deleted file's only side: the agent-changes commit it was listed with. The base commit alone
  // does not tell an attempt from the one a refine put in its place.
  agent?: string;
}

// The parts of a URI a side is written as and read back from.
export interface UriParts {
  authority: string;
  path: string;
  query: string;
}

const idPattern = /^[A-Za-z0-9_-]{1,128}$/;
const commitPattern = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/;
// The path inside a commit, as the files route takes it: never a host path.
const validPath = (path: string) => path !== "" && !/[\\\0]/.test(path) && path.split("/").every((part) => part !== "" && part !== "." && part !== "..");

export function sideUri(side: Side): UriParts {
  return { authority: side.task, path: "/" + side.path, query: new URLSearchParams({ at: side.at, commit: side.commit, ...(side.agent ? { agent: side.agent } : {}) }).toString() };
}

export function parseSide(uri: UriParts): Side | null {
  const query = new URLSearchParams(uri.query);
  const at = query.get("at");
  const commit = query.get("commit") ?? "";
  const agent = query.get("agent");
  const path = uri.path.startsWith("/") ? uri.path.slice(1) : "";
  if (!idPattern.test(uri.authority) || (at !== "base" && at !== "agent" && at !== "none") || !commitPattern.test(commit) || !validPath(path)) return null;
  if (agent !== null && !commitPattern.test(agent)) return null;
  return { task: uri.authority, at, commit, path, ...(agent === null ? {} : { agent }) };
}

export type Call = (method: string, args: unknown[]) => Promise<BridgeResult<unknown>>;

export type UnreadableReason = "missing" | "moved" | "too_large" | "not_a_file" | "failed";
export class Unreadable extends Error {
  constructor(readonly reason: UnreadableReason, message: string) {
    super(message);
  }
}

const newerChanges = "the task has newer changes";

export function decodeContent(view: FileView): Uint8Array {
  const content = view.content ?? "";
  return view.encoding === "base64" ? Uint8Array.from(Buffer.from(content, "base64")) : new TextEncoder().encode(content);
}

export interface Contents {
  read(side: Side): Promise<Uint8Array>;
}

// What a commit holds never changes, so a side once read is kept, up to this many bytes in all.
const keptBytes = 64 << 20;

export function createContents(call: Call, limit = keptBytes): Contents {
  const kept = new Map<string, Uint8Array>();
  // VS Code stats and reads a file at once: both wait on one request.
  const reading = new Map<string, Promise<Uint8Array>>();
  let total = 0;
  const ask = async (args: unknown[]): Promise<FileView> => {
    const result = await call("files", args);
    if (!result.ok) throw new Unreadable(result.error.status === 404 ? "missing" : "failed", result.error.message);
    return result.value as FileView;
  };
  // Refuses the side unless commit is still the task's newest agent-changes commit, which a listing
  // of the root folder names.
  const mustBeNewest = async (side: Side, commit: string) => {
    if ((await ask([side.task, ""])).commit !== commit) throw moved(side, commit);
  };
  const moved = (side: Side, commit: string) => new Unreadable("moved", `${plain(side.path)} is no longer at ${commit.slice(0, 12)}: ${newerChanges}`);
  const fetch = async (side: Side, key: string): Promise<Uint8Array> => {
    let view: FileView;
    try {
      view = await ask(side.at === "base" ? [side.task, side.path, "base"] : [side.task, side.path]);
    } catch (error) {
      // A file a newer attempt removed is not found, and that answer names no commit.
      if (side.at === "agent" && error instanceof Unreadable && error.reason === "missing") await mustBeNewest(side, side.commit);
      throw error;
    }
    if (view.commit !== side.commit) throw moved(side, side.commit);
    if (side.agent) await mustBeNewest(side, side.agent);
    if (view.type !== "blob") throw new Unreadable("not_a_file", `${plain(side.path)} is not a file there`);
    if (view.truncated) throw new Unreadable("too_large", `${plain(side.path)} is over the 1 MiB read limit`);
    const bytes = decodeContent(view);
    for (const [k, v] of kept) {
      if (total + bytes.length <= limit) break;
      kept.delete(k);
      total -= v.length;
    }
    kept.set(key, bytes);
    total += bytes.length;
    return bytes;
  };
  return {
    read(side) {
      if (side.at === "none") return Promise.resolve(new Uint8Array());
      const key = [side.task, side.at, side.commit, side.agent ?? "", side.path].join("\0");
      const hit = kept.get(key);
      if (hit) return Promise.resolve(hit);
      let pending = reading.get(key);
      if (!pending) {
        pending = fetch(side, key).finally(() => reading.delete(key));
        reading.set(key, pending);
      }
      return pending;
    },
  };
}

export interface DiffEntry {
  path: string;
  left: Side;
  right: Side;
}
export interface Skipped {
  path: string;
  reason: string;
}

// Why a changed file is named and not opened, before anything is read; null when it may open.
function notOpened(f: ChangedFile): string | null {
  if (f.path_raw !== undefined || f.old_path_raw !== undefined) return "its name is not UTF-8";
  if (f.binary) return "binary";
  const modes = [f.old_mode, f.new_mode];
  if (modes.includes("120000")) return "a symbolic link";
  if (modes.includes("160000")) return "a submodule";
  return null;
}

// How many files' sides are read at once.
const parallelReads = 4;

// One entry per changed file: an edit between its two sides, a rename between its old and new
// paths, an added or deleted file against an empty side. Both sides are read here, so a file over
// the read limit is named rather than opened. One side from a newer attempt means the rest are from
// one the task has left: none of them opens.
export async function planDiffs(changes: Changes, contents: Contents): Promise<{ entries: DiffEntry[]; skipped: Skipped[] }> {
  const planned: ({ entry: DiffEntry } | { skipped: Skipped })[] = [];
  const plan = async (f: ChangedFile): Promise<{ entry: DiffEntry } | { skipped: Skipped }> => {
    const why = notOpened(f);
    if (why) return { skipped: { path: f.path, reason: why } };
    const kind = f.status[0];
    const left: Side = { task: changes.task, at: kind === "A" ? "none" : "base", commit: changes.base, path: f.old_path || f.path, ...(kind === "D" ? { agent: changes.commit } : {}) };
    const right: Side = { task: changes.task, at: kind === "D" ? "none" : "agent", commit: changes.commit, path: f.path };
    try {
      await contents.read(left);
      await contents.read(right);
    } catch (error) {
      const known: Partial<Record<UnreadableReason, string>> = { too_large: "over the 1 MiB read limit", moved: newerChanges };
      const reason = (error instanceof Unreadable && known[error.reason]) || (error instanceof Error ? error.message : String(error));
      return { skipped: { path: f.path, reason } };
    }
    return { entry: { path: f.path, left, right } };
  };
  let next = 0;
  const worker = async () => {
    while (next < changes.files.length) {
      const i = next++;
      planned[i] = await plan(changes.files[i]!);
    }
  };
  await Promise.all(Array.from({ length: Math.min(parallelReads, changes.files.length) }, worker));
  if (planned.some((p) => "skipped" in p && p.skipped.reason === newerChanges)) {
    return { entries: [], skipped: planned.map((p) => ("skipped" in p ? p.skipped : { path: p.entry.path, reason: newerChanges })) };
  }
  return {
    entries: planned.flatMap((p) => ("entry" in p ? [p.entry] : [])),
    skipped: planned.flatMap((p) => ("skipped" in p ? [p.skipped] : [])),
  };
}

// What VS Code's multi-file diff view takes for each entry: the file it names, then the two
// sides; a deleted file is named by its old side.
export function resourcesOf(entries: DiffEntry[]): [Side, Side, Side][] {
  return entries.map((e) => [e.right.at === "none" ? e.left : e.right, e.left, e.right]);
}

export interface ChangesActions {
  call: Call;
  contents: Contents;
  pick: Pick;
  info: (message: string) => void;
  error: (message: string) => void;
  // The task the status bar follows, preselected in the pick.
  followed: () => string | undefined;
  // Opens the entries in VS Code's diff view under this title.
  open: (title: string, entries: DiffEntry[]) => Promise<void>;
  // Runs work while a notice with this title shows it is under way.
  progress: <T>(title: string, work: () => Promise<T>) => Promise<T>;
}

export interface Shown {
  title: string;
  entries: DiffEntry[];
  skipped: Skipped[];
}

// A name in a notice as plain text: VS Code renders [text](link) in one as a link, and a control
// or format character would hide what a name really is.
export function plain(text: string): string {
  return text.replace(/[\p{Cc}\p{Cf}]/gu, (c) => `<U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}>`).replaceAll("](", "] (");
}

const named = (skipped: Skipped[]) => {
  const listed = skipped.slice(0, 10).map((s) => `${plain(s.path)} (${plain(s.reason)})`).join(", ");
  return `Not opened: ${listed}${skipped.length > 10 ? ` and ${skipped.length - 10} more` : ""}.`;
};

export async function showChanges(a: ChangesActions): Promise<Shown | undefined> {
  const listed = await a.call("listTasks", []);
  if (!listed.ok) {
    a.error(`Ada could not list the tasks: ${listed.error.message}`);
    return undefined;
  }
  const changed = (listed.value as Task[]).filter((t) => t.attempt?.tested_commit);
  if (changed.length === 0) {
    a.info("No task has changes yet.");
    return undefined;
  }
  const followed = changed.findIndex((t) => t.id === a.followed());
  const task = await a.pick(changed.map((t) => ({ label: t.objective, description: t.state.replace(/_/g, " "), value: t })), {
    title: "Show a task's changes",
    placeholder: "The task whose changes open in the diff view",
    active: followed < 0 ? undefined : followed,
  });
  if (!task) return undefined;
  const read = await a.call("changes", [task.id]);
  if (!read.ok) {
    a.error(`Ada could not read the changes: ${read.error.message}`);
    return undefined;
  }
  const set = read.value as Changes;
  if (set.files.length === 0) {
    a.info(`"${plain(task.objective)}" changed no file.`);
    return undefined;
  }
  const { entries, skipped } = await a.progress(`Reading the changes of "${plain(task.objective)}"`, () => planDiffs(set, a.contents));
  const title = `Ada: the changes of "${plain(task.objective)}"`;
  if (entries.length > 0) await a.open(title, entries);
  const notes = [skipped.length > 0 ? named(skipped) : "", set.files_truncated ? `Ada lists ${set.files.length} of the ${set.total} changed files.` : ""].filter(Boolean);
  if (notes.length > 0) a.info(notes.join(" "));
  return { title, entries, skipped };
}
