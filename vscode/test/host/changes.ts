import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { readdir, readFile } from "node:fs/promises";
import path from "node:path";
import { promisify } from "node:util";
import * as vscode from "vscode";
import type { Capabilities, Task } from "../../../ui/src/client/api";
import { defaultPolicy } from "../../../ui/src/workspace/policy";
import { changesScheme, createContents, type Shown, type Side } from "../../src/changes";
import { ChangesFileSystem, uriOf } from "../../src/changesHost";
import type { AdaExtension } from "../../src/extension";
import type { PanelCalls } from "./panel";
import { acceptOnly, type Imported } from "./workspace";

// A task's changes in VS Code's diff view, against the real adad: the task imported from the
// workspace runs with editengine's diff edits, and its changes open as diffs whose sides are the
// base and agent-changes bytes from Ada's clone; a binary file and one over the read limit are
// named, not opened; the diff view's file system refuses a write; after a refine nothing of the
// earlier attempt can be read again, a deleted file included; the checkout is unchanged.

const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

function fail(message: string): never {
  throw new Error(`changes: ${message}`);
}

const objective = "complete the diff view";
// The finding that gives editengine's refine a change of its own (refineFinding there).
const refineFinding = "add one more line to src/edit.txt";
// What editengine writes for this objective (desktop/e2e/editengine, diffEdits).
const renamed = "the first line\nthe second line\nthe third line\nthe fourth line\nthe fifth line\nthe sixth line\n";
const agentBytes: Record<string, string> = {
  "src/edit.txt": "one\ntwo, from the agent\n",
  "src/new-name.txt": renamed + "and one line more\n",
  "src/added.txt": "added by the agent\n",
};

// The checkout as the user sees it: every file's bytes outside .git, the commit and git's status.
async function checkoutHash(root: string): Promise<string> {
  const hash = createHash("sha256");
  const walk = async (dir: string): Promise<void> => {
    for (const entry of (await readdir(dir, { withFileTypes: true })).sort((a, b) => a.name.localeCompare(b.name))) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        if (entry.name !== ".git") await walk(full);
      } else {
        hash.update(path.relative(root, full)).update("\0").update(await readFile(full)).update("\0");
      }
    }
  };
  await walk(root);
  const git = async (...args: string[]) => (await promisify(execFile)("git", args, { cwd: root })).stdout;
  hash.update(await git("rev-parse", "HEAD")).update(await git("status", "--porcelain", "--untracked-files=all"));
  return hash.digest("hex");
}

export async function changesScenario(api: AdaExtension, { value }: PanelCalls, imported: Imported): Promise<void> {
  const ws = api.workspace ?? fail("the extension offers no test view of its quick picks");
  const root = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? fail("no workspace folder is open");
  const before = await checkoutHash(root);

  // A task on the imported folder's snapshot, run readonly to its review.
  const snapshot = await value<{ id: string }>("snapshot", [imported.handle, { untracked: [], include_sensitive: [] }]);
  const created = await value<Task>("createTask", [{ project: imported.project, objective, snapshot: snapshot.id }]);
  const ready = await value<Task>("ready", [created.id, created.revision]);
  const matrix = await value<Capabilities>("capabilities", []);
  await value("start", [ready.id, ready.revision, { ...defaultPolicy(matrix), mode: "readonly" }]);
  const reviewed = async (): Promise<Task> => {
    for (let waited = 0; ; waited += 250) {
      const task = await value<Task>("getTask", [created.id]);
      if (task.state === "awaiting_review") return task;
      if (waited > 90_000 || ["failed", "canceled"].includes(task.state)) fail(`the task never reached its review: ${JSON.stringify(task)}`);
      await delay(250);
    }
  };
  const task = await reviewed();

  // The palette offers the tasks with changes: this one alone.
  const showing = vscode.commands.executeCommand<Shown | undefined>("adanext.showChanges");
  await acceptOnly(await ws.nextPick(), objective);
  const shown = (await showing) ?? fail("the changes did not open");

  const pairs = Object.fromEntries(shown.entries.map((e) => [e.path, `${e.left.at}:${e.left.path} -> ${e.right.at}:${e.right.path}`]));
  const expected = {
    "src/edit.txt": "base:src/edit.txt -> agent:src/edit.txt",
    "src/new-name.txt": "base:src/old-name.txt -> agent:src/new-name.txt",
    "src/added.txt": "none:src/added.txt -> agent:src/added.txt",
    "src/remove.txt": "base:src/remove.txt -> none:src/remove.txt",
  };
  if (JSON.stringify(pairs, Object.keys(expected).sort()) !== JSON.stringify(expected, Object.keys(expected).sort()) || shown.entries.length !== 4) fail(`the diffs are ${JSON.stringify(pairs)}`);
  const skipped = Object.fromEntries(shown.skipped.map((s) => [s.path, s.reason]));
  if (skipped["src/big.txt"] !== "over the 1 MiB read limit" || skipped["src/image.bin"] !== "binary" || shown.skipped.length !== 2) fail(`named, not opened: ${JSON.stringify(shown.skipped)}`);

  // VS Code's own diff view, under the title the command gave (VS Code adds the number of files).
  for (let waited = 0; vscode.window.tabGroups.activeTabGroup.activeTab?.label !== `${shown.title} (4 files)`; waited += 250) {
    if (waited > 10_000) fail(`the active tab is "${vscode.window.tabGroups.activeTabGroup.activeTab?.label}", not "${shown.title} (4 files)"`);
    await delay(250);
  }

  // Each side, read through VS Code from the diff view's file system, holds the base or the
  // agent's bytes; an empty side holds none.
  const bytesOf = async (side: Side): Promise<string> => {
    if (side.at === "none") return "";
    if (side.at === "base") return readFile(path.join(root, side.path), "utf8");
    return agentBytes[side.path] ?? fail(`no agent bytes are known for ${side.path}`);
  };
  for (const e of shown.entries) {
    for (const side of [e.left, e.right]) {
      const uri = uriOf(side);
      if (uri.scheme !== changesScheme) fail(`${e.path} is read from ${uri.scheme}`);
      const read = new TextDecoder().decode(await vscode.workspace.fs.readFile(uri));
      if (read !== (await bytesOf(side))) fail(`${e.path}'s ${side.at} side holds ${JSON.stringify(read.slice(0, 80))}`);
    }
  }

  // The diff view's file system is read-only, and a write through it is refused.
  if (vscode.workspace.fs.isWritableFileSystem(changesScheme) !== false) fail("VS Code takes the diff view's file system as writable");
  const target = uriOf(shown.entries[0]!.right);
  const wrote = await Promise.resolve(vscode.workspace.fs.writeFile(target, new TextEncoder().encode("written\n"))).then(() => "written", (error: unknown) => (error instanceof vscode.FileSystemError ? error.code : String(error)));
  if (wrote !== "NoPermissions") fail(`a write to ${target.toString()} answered ${wrote}`);
  // VS Code stops that write before the provider; the provider refuses each write itself too.
  const provider = new ChangesFileSystem(createContents(async () => fail("the provider read for a write")));
  for (const [name, write] of [
    ["writeFile", () => provider.writeFile(target)],
    ["delete", () => provider.delete(target)],
    ["rename", () => provider.rename(target)],
    ["createDirectory", () => provider.createDirectory(target)],
  ] as const) {
    let code = "nothing thrown";
    try {
      write();
    } catch (error) {
      code = error instanceof vscode.FileSystemError ? error.code : String(error);
    }
    if (code !== "NoPermissions") fail(`the provider's ${name} answered ${code}`);
  }

  // A refine puts another attempt in its place. A window that reads the earlier diffs anew, as a
  // restarted one does, gets none of that attempt's sides, the deleted file's among them.
  await value("addFinding", [task.id, refineFinding]);
  await value("refine", [task.id, task.revision, { ...defaultPolicy(matrix), mode: "readonly", acknowledge_provider_changes: false }]);
  await reviewed();
  const anew = new ChangesFileSystem(createContents(async (method, args) => ({ ok: true, value: await value(method, args) })));
  for (const e of shown.entries) {
    const side = e.right.at === "none" ? e.left : e.right;
    const got = await anew.readFile(uriOf(side)).then(() => "read", (error: unknown) => (error instanceof vscode.FileSystemError ? `${error.code}: ${error.message}` : String(error)));
    if (!got.startsWith("Unavailable") || !got.includes("newer changes")) fail(`after a refine, ${e.path} of the earlier attempt answered ${got}`);
  }
  const again = vscode.commands.executeCommand<Shown | undefined>("adanext.showChanges");
  await acceptOnly(await ws.nextPick(), objective);
  const refined = (await again) ?? fail("the refined changes did not open");
  if (refined.entries.length !== 4 || refined.entries.some((e) => e.right.at === "agent" && e.right.commit === shown.entries[0]!.right.commit)) fail(`after a refine the diffs are ${JSON.stringify(refined)}`);

  if ((await checkoutHash(root)) !== before) fail("the checkout changed");
}
