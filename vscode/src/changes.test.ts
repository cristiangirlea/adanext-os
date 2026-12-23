import { describe, expect, it } from "vitest";
import type { BridgeResult, ChangedFile, Changes, FileView, Task } from "../../ui/src/client/api";
import { createContents, parseSide, planDiffs, resourcesOf, showChanges, sideUri, type ChangesActions, type DiffEntry, type Side } from "./changes";
import type { PickItem } from "./workspace";

// A task's changes in VS Code's diff view: both sides read from Ada's clone through adad, the
// base at the imported-changes commit and the other at the agent-changes commit, each checked
// against the commit the changes named; a binary file, one over the read limit, a link, a
// submodule and a name that is not UTF-8 are named and not opened.

const base = "b".repeat(40);
const agent = "a".repeat(40);

function file(over: Partial<ChangedFile>): ChangedFile {
  return { path: "x.txt", status: "M", old_mode: "100644", new_mode: "100644", binary: false, added: 1, deleted: 1, patch: "", patch_truncated: false, provider: false, ...over };
}
function changes(files: ChangedFile[], over: Partial<Changes> = {}): Changes {
  return { task: "t1", attempt: "a1", base, commit: agent, tip: agent, stale: false, generation: 0, files, total: files.length, files_truncated: false, bytes_truncated: false, total_capped: false, provider_changes: null, provider_flagged: false, checks: [], secrets: null, ...over };
}
function blob(commit: string, path: string, content: string, over: Partial<FileView> = {}): FileView {
  return { task: "t1", commit, path, type: "blob", mode: "100644", size: content.length, encoding: "utf-8", content, truncated: false, ...over };
}

// A fake adad's files route: base and agent trees by path, recording every call. newest is the
// task's agent-changes commit now, which its root folder answers.
function clone(trees: { base: Record<string, FileView>; agent: Record<string, FileView> }, newest = agent) {
  const calls: unknown[][] = [];
  const call = async (method: string, args: unknown[]): Promise<BridgeResult<unknown>> => {
    calls.push([method, ...args]);
    if (method !== "files") return { ok: false, error: { code: "malformed_call", status: 0, message: method } };
    if (args[1] === "") return { ok: true, value: { task: "t1", commit: newest, path: "", type: "tree", mode: "040000", entries: [], size: -1, truncated: false } };
    const view = (args[2] === "base" ? trees.base : trees.agent)[args[1] as string];
    return view ? { ok: true, value: view } : { ok: false, error: { code: "not_found", status: 404, message: "not found" } };
  };
  return { calls, call };
}

const text = (bytes: Uint8Array) => new TextDecoder().decode(bytes);

describe("a side's URI", () => {
  it("carries the task, the commit, which side and the path, and reads back as it was written", () => {
    const side: Side = { task: "t1", at: "base", commit: base, path: "src/a b#?.ts" };
    const uri = sideUri(side);
    expect(uri.authority).toBe("t1");
    expect(uri.path).toBe("/src/a b#?.ts");
    expect(parseSide(uri)).toEqual(side);
    const deleted: Side = { ...side, agent };
    expect(parseSide(sideUri(deleted))).toEqual(deleted);
  });

  it("reads nothing from a URI a side was not written as", () => {
    const good = sideUri({ task: "t1", at: "agent", commit: agent, path: "a.txt" });
    for (const uri of [
      { ...good, authority: "../t1" },
      { ...good, authority: "" },
      { ...good, path: "a.txt" },
      { ...good, path: "/" },
      { ...good, path: "/../a.txt" },
      { ...good, path: "/C:\\x" },
      { ...good, query: "at=tip&commit=" + agent },
      { ...good, query: "at=agent&commit=abc" },
      { ...good, query: "at=agent" },
      { ...good, query: `at=base&commit=${base}&agent=abc` },
    ]) {
      expect(parseSide(uri), JSON.stringify(uri)).toBeNull();
    }
  });
});

describe("reading a side", () => {
  it("reads the base side at base and the other at the agent-changes commit, keeping what a commit gave", async () => {
    const c = clone({ base: { "a.txt": blob(base, "a.txt", "old\n") }, agent: { "a.txt": blob(agent, "a.txt", "new\n") } });
    const contents = createContents(c.call);
    expect(text(await contents.read({ task: "t1", at: "base", commit: base, path: "a.txt" }))).toBe("old\n");
    expect(text(await contents.read({ task: "t1", at: "agent", commit: agent, path: "a.txt" }))).toBe("new\n");
    await contents.read({ task: "t1", at: "agent", commit: agent, path: "a.txt" });
    expect(c.calls).toEqual([["files", "t1", "a.txt", "base"], ["files", "t1", "a.txt"]]);
  });

  it("gives an empty side without a call, and the bytes of base64 content as they are", async () => {
    const c = clone({ base: {}, agent: { "b.dat": blob(agent, "b.dat", "/wAB", { encoding: "base64" }) } });
    const contents = createContents(c.call);
    expect(await contents.read({ task: "t1", at: "none", commit: base, path: "b.dat" })).toEqual(new Uint8Array());
    expect(Array.from(await contents.read({ task: "t1", at: "agent", commit: agent, path: "b.dat" }))).toEqual([0xff, 0x00, 0x01]);
    expect(c.calls).toHaveLength(1);
  });

  it("refuses a read that answers another commit, a truncated file, something that is not a file, or adad's refusal", async () => {
    const moved = "c".repeat(40);
    const c = clone({
      base: {},
      agent: {
        "moved.txt": blob(moved, "moved.txt", "later\n"),
        "big.txt": blob(agent, "big.txt", "x", { truncated: true, size: 2 << 20 }),
        dir: { task: "t1", commit: agent, path: "dir", type: "tree", mode: "040000", entries: [], size: -1, truncated: false },
      },
    });
    const contents = createContents(c.call);
    const read = (path: string) => contents.read({ task: "t1", at: "agent", commit: agent, path });
    await expect(read("moved.txt")).rejects.toMatchObject({ reason: "moved" });
    await expect(read("big.txt")).rejects.toMatchObject({ reason: "too_large" });
    await expect(read("dir")).rejects.toMatchObject({ reason: "not_a_file" });
    await expect(read("gone.txt")).rejects.toMatchObject({ reason: "missing" });
    // A refused read is not kept: the next one asks again.
    await expect(read("big.txt")).rejects.toMatchObject({ reason: "too_large" });
    expect(c.calls.filter((call) => call[2] === "big.txt")).toHaveLength(2);
  });

  it("reads a deleted file's side only while its attempt's changes are the task's newest", async () => {
    const trees = { base: { "gone.txt": blob(base, "gone.txt", "bye\n") }, agent: {} };
    const gone: Side = { task: "t1", at: "base", commit: base, path: "gone.txt", agent };
    const later = "c".repeat(40);
    await expect(createContents(clone(trees, later).call).read(gone)).rejects.toMatchObject({ reason: "moved" });
    // One listing of the root folder answers it.
    const c = clone(trees);
    expect(text(await createContents(c.call).read(gone))).toBe("bye\n");
    expect(c.calls).toEqual([["files", "t1", "gone.txt", "base"], ["files", "t1", ""]]);
    // Another file's base side is paired with one that is checked itself.
    await createContents(c.call).read({ ...gone, agent: undefined });
    expect(c.calls).toHaveLength(3);
  });

  it("tells a file a newer attempt removed from one that was never there", async () => {
    const side: Side = { task: "t1", at: "agent", commit: agent, path: "added.txt" };
    await expect(createContents(clone({ base: {}, agent: {} }, "c".repeat(40)).call).read(side)).rejects.toMatchObject({ reason: "moved" });
    await expect(createContents(clone({ base: {}, agent: {} }).call).read(side)).rejects.toMatchObject({ reason: "missing" });
  });

  it("does not read a deleted file's side when the task cannot be read", async () => {
    const c = clone({ base: { "gone.txt": blob(base, "gone.txt", "bye\n") }, agent: {} });
    const call = async (method: string, args: unknown[]): Promise<BridgeResult<unknown>> =>
      args[1] === "" ? { ok: false, error: { code: "busy", status: 503, message: "server busy" } } : c.call(method, args);
    await expect(createContents(call).read({ task: "t1", at: "base", commit: base, path: "gone.txt", agent })).rejects.toMatchObject({ reason: "failed", message: "server busy" });
  });

  it("names the path in a refused read's message as plain text", async () => {
    const path = "[run](command:workbench.action.reloadWindow)\u202e";
    const c = clone({ base: {}, agent: { [path]: blob("c".repeat(40), path, "later\n") } });
    await expect(createContents(c.call).read({ task: "t1", at: "agent", commit: agent, path })).rejects.toThrow("[run] (command:workbench.action.reloadWindow)<U+202E> is no longer at");
  });
});

describe("reading a side twice at once", () => {
  it("asks adad once, and counts what it keeps once, so eviction keeps what fits", async () => {
    const c = clone({ base: {}, agent: { "a.txt": blob(agent, "a.txt", "aaaaa\n"), "b.txt": blob(agent, "b.txt", "bbbbb\n") } });
    // Room for both six-byte files and no more.
    const contents = createContents(c.call, 12);
    const side = (path: string): Side => ({ task: "t1", at: "agent", commit: agent, path });
    await Promise.all([contents.read(side("a.txt")), contents.read(side("a.txt"))]);
    await contents.read(side("b.txt"));
    await contents.read(side("a.txt"));
    await contents.read(side("b.txt"));
    expect(c.calls.map((call) => call[2])).toEqual(["a.txt", "b.txt"]);
  });
});

describe("the diff view's resources", () => {
  it("names each entry by its new side, or by its old one for a deleted file", () => {
    const side = (at: Side["at"], path: string): Side => ({ task: "t1", at, commit: at === "base" ? base : agent, path });
    const edit = { path: "a.txt", left: side("base", "a.txt"), right: side("agent", "a.txt") };
    const gone = { path: "b.txt", left: side("base", "b.txt"), right: side("none", "b.txt") };
    const added = { path: "c.txt", left: side("none", "c.txt"), right: side("agent", "c.txt") };
    expect(resourcesOf([edit, gone, added])).toEqual([
      [edit.right, edit.left, edit.right],
      [gone.left, gone.left, gone.right],
      [added.right, added.left, added.right],
    ]);
  });
});

describe("planning the diffs", () => {
  const trees = {
    base: {
      "edit.txt": blob(base, "edit.txt", "one\n"),
      "old.txt": blob(base, "old.txt", "moved\n"),
      "gone.txt": blob(base, "gone.txt", "bye\n"),
    },
    agent: {
      "edit.txt": blob(agent, "edit.txt", "one\ntwo\n"),
      "new.txt": blob(agent, "new.txt", "moved\nand more\n"),
      "added.txt": blob(agent, "added.txt", "hello\n"),
      "big.txt": blob(agent, "big.txt", "x", { truncated: true }),
    },
  };

  it("reads a few files at once and keeps the entries in the changes' order", async () => {
    let open = 0;
    let most = 0;
    const files = Array.from({ length: 12 }, (_, i) => `f${i}.txt`);
    const contents = {
      read: async (s: Side) => {
        most = Math.max(most, ++open);
        await new Promise((resolve) => setTimeout(resolve, s.path === "f0.txt" ? 20 : 1));
        open--;
        return new Uint8Array();
      },
    };
    const plan = await planDiffs(changes(files.map((path) => file({ path }))), contents);
    expect(plan.entries.map((e) => e.path)).toEqual(files);
    expect(most).toBeGreaterThan(1);
    expect(most).toBeLessThanOrEqual(4);
  });

  it("pairs each changed file's sides: an edit, a rename between its two paths, an addition and a deletion against an empty side", async () => {
    const c = clone(trees);
    const plan = await planDiffs(changes([
      file({ path: "edit.txt" }),
      file({ path: "new.txt", old_path: "old.txt", status: "R", similarity: 80 }),
      file({ path: "added.txt", status: "A", old_mode: "000000" }),
      file({ path: "gone.txt", status: "D", new_mode: "000000" }),
    ]), createContents(c.call));
    const pairs = plan.entries.map((e: DiffEntry) => [e.path, `${e.left.at}:${e.left.path}`, `${e.right.at}:${e.right.path}`]);
    expect(pairs).toEqual([
      ["edit.txt", "base:edit.txt", "agent:edit.txt"],
      ["new.txt", "base:old.txt", "agent:new.txt"],
      ["added.txt", "none:added.txt", "agent:added.txt"],
      ["gone.txt", "base:gone.txt", "none:gone.txt"],
    ]);
    for (const e of plan.entries) {
      expect(e.left.commit).toBe(base);
      expect(e.right.commit).toBe(agent);
    }
    // Only a deleted file has no side of its own from the attempt.
    expect(plan.entries.map((e) => e.left.agent)).toEqual([undefined, undefined, undefined, agent]);
    expect(plan.skipped).toEqual([]);
  });

  it("opens nothing once one side is from a newer attempt, and names every file", async () => {
    const later = "c".repeat(40);
    const files = [
      file({ path: "gone.txt", status: "D", new_mode: "000000" }),
      file({ path: "edit.txt" }),
      file({ path: "added.txt", status: "A", old_mode: "000000" }),
      file({ path: "image.png", binary: true }),
    ];
    const why = "the task has newer changes";
    const all = [
      { path: "gone.txt", reason: why },
      { path: "edit.txt", reason: why },
      { path: "added.txt", reason: why },
      { path: "image.png", reason: "binary" },
    ];
    // The refine lands between two reads: only the added file answers the newer commit.
    const midway = clone({ base: trees.base, agent: { ...trees.agent, "added.txt": blob(later, "added.txt", "hello again\n") } });
    expect(await planDiffs(changes(files), createContents(midway.call))).toEqual({ entries: [], skipped: all });
    // The newer attempt has no such file at all.
    const removed = clone({ base: trees.base, agent: { "edit.txt": trees.agent["edit.txt"] } }, later);
    expect(await planDiffs(changes(files), createContents(removed.call))).toEqual({ entries: [], skipped: all });
    // A set of deleted files alone.
    const deleted = clone(trees, later);
    expect(await planDiffs(changes([files[0]!]), createContents(deleted.call))).toEqual({ entries: [], skipped: [all[0]] });
  });

  it("names a binary file, one over the read limit, a link, a submodule and a name that is not UTF-8, and opens none of them", async () => {
    const c = clone(trees);
    const plan = await planDiffs(changes([
      file({ path: "edit.txt" }),
      file({ path: "image.png", binary: true }),
      file({ path: "big.txt", status: "A", old_mode: "000000" }),
      file({ path: "link", new_mode: "120000" }),
      file({ path: "lib", status: "A", old_mode: "000000", new_mode: "160000" }),
      file({ path: "caf\uFFFD.txt", path_raw: "Y2Fm6S50eHQ=" }),
    ]), createContents(c.call));
    expect(plan.entries.map((e) => e.path)).toEqual(["edit.txt"]);
    expect(plan.skipped).toEqual([
      { path: "image.png", reason: "binary" },
      { path: "big.txt", reason: "over the 1 MiB read limit" },
      { path: "link", reason: "a symbolic link" },
      { path: "lib", reason: "a submodule" },
      { path: "caf\uFFFD.txt", reason: "its name is not UTF-8" },
    ]);
    // Neither the binary file, the link, the submodule nor the odd name was read.
    expect(c.calls.map((call) => call[2]).sort()).toEqual(["big.txt", "edit.txt", "edit.txt"]);
  });
});

describe("the palette's Show changes", () => {
  const task = (id: string, objective: string, tested?: string): Task => ({ id, objective, state: tested ? "awaiting_review" : "ready", attempt: tested ? { tested_commit: tested } : null }) as unknown as Task;

  function actions(answers: Record<string, BridgeResult<unknown>>, choose: (items: PickItem<unknown>[]) => number | undefined, followed?: string) {
    const said: string[] = [];
    const opened: { title: string; entries: DiffEntry[] }[] = [];
    const offered: { labels: string[]; active?: number }[] = [];
    const calls: string[] = [];
    let progress: string | undefined;
    const call = async (method: string, args: unknown[]): Promise<BridgeResult<unknown>> => {
      calls.push(progress && method === "files" ? `${method} during "${progress}"` : method);
      if (method === "files") {
        const at = args[2] === "base" ? base : agent;
        return { ok: true, value: blob(at, args[1] as string, `${args[1]} at ${args[2] ?? "agent"}\n`) };
      }
      return answers[method] ?? { ok: false, error: { code: "unknown", status: 500, message: `no answer for ${method}` } };
    };
    const a: ChangesActions = {
      call,
      contents: createContents(call),
      pick: async <T,>(items: PickItem<T>[], options: { title: string; placeholder: string; active?: number }) => {
        offered.push({ labels: items.map((i) => i.label), active: options.active });
        const n = choose(items as PickItem<unknown>[]);
        return n === undefined ? undefined : items[n]!.value;
      },
      info: (m) => said.push(`info: ${m}`),
      error: (m) => said.push(`error: ${m}`),
      followed: () => followed,
      open: async (title, entries) => void opened.push({ title, entries }),
      progress: async (title, work) => {
        progress = title;
        try {
          return await work();
        } finally {
          progress = undefined;
        }
      },
    };
    return { a, said, opened, offered, calls };
  }

  it("offers the tasks with changes, the followed one preselected, and opens the picked task's diffs", async () => {
    const f = actions({
      listTasks: { ok: true, value: [task("t0", "no work yet"), task("t1", "fix the parser", agent), task("t2", "rename things", agent)] },
      changes: { ok: true, value: changes([file({ path: "edit.txt" }), file({ path: "pic.png", binary: true })]) },
    }, (items) => items.length - 1, "t2");
    const shown = await showChanges(f.a);
    expect(f.offered).toEqual([{ labels: ["fix the parser", "rename things"], active: 1 }]);
    expect(f.calls).toEqual(["listTasks", "changes", 'files during "Reading the changes of \"rename things\""', 'files during "Reading the changes of \"rename things\""']);
    expect(f.opened.map((o) => [o.title, o.entries.map((e) => e.path)])).toEqual([["Ada: the changes of \"rename things\"", ["edit.txt"]]]);
    expect(f.said).toEqual(["info: Not opened: pic.png (binary)."]);
    expect(shown?.skipped).toEqual([{ path: "pic.png", reason: "binary" }]);
  });

  it("says so when no task has changes, a pick is dismissed, the changes cannot be read, or a task changed nothing", async () => {
    let f = actions({ listTasks: { ok: true, value: [task("t0", "no work yet")] } }, () => 0);
    expect(await showChanges(f.a)).toBeUndefined();
    expect(f.said).toEqual(["info: No task has changes yet."]);
    expect(f.offered).toEqual([]);

    f = actions({ listTasks: { ok: true, value: [task("t1", "fix", agent)] } }, () => undefined);
    expect(await showChanges(f.a)).toBeUndefined();
    expect(f.calls).toEqual(["listTasks"]);

    f = actions({ listTasks: { ok: true, value: [task("t1", "fix", agent)] }, changes: { ok: false, error: { code: "no_changes", status: 409, message: "the task has no agent-changes commit" } } }, () => 0);
    await showChanges(f.a);
    expect(f.said).toEqual(["error: Ada could not read the changes: the task has no agent-changes commit"]);
    expect(f.opened).toEqual([]);

    f = actions({ listTasks: { ok: true, value: [task("t1", "fix", agent)] }, changes: { ok: true, value: changes([]) } }, () => 0);
    await showChanges(f.a);
    expect(f.said).toEqual(["info: \"fix\" changed no file."]);
    expect(f.opened).toEqual([]);
  });

  it("names files and the task in plain text: no link VS Code would render, no hidden character", async () => {
    const f = actions({
      listTasks: { ok: true, value: [task("t1", "fix [it](https://example.invalid)\u202e", agent)] },
      changes: { ok: true, value: changes([file({ path: "[run](command:workbench.action.reloadWindow)", binary: true }), file({ path: "notes/rtl\u202etxt.md", binary: true })]) },
    }, () => 0);
    await showChanges(f.a);
    expect(f.said).toEqual(["info: Not opened: [run] (command:workbench.action.reloadWindow) (binary), notes/rtl<U+202E>txt.md (binary)."]);

    const empty = actions({ listTasks: { ok: true, value: [task("t1", "fix [it](https://example.invalid)\u202e", agent)] }, changes: { ok: true, value: changes([]) } }, () => 0);
    await showChanges(empty.a);
    expect(empty.said).toEqual(['info: "fix [it] (https://example.invalid)<U+202E>" changed no file.']);
  });

  it("opens nothing when every changed file is one it only names, and says how many files the list left out", async () => {
    const f = actions({
      listTasks: { ok: true, value: [task("t1", "fix", agent)] },
      changes: { ok: true, value: changes([file({ path: "a.bin", binary: true })], { files_truncated: true, total: 900 }) },
    }, () => 0);
    await showChanges(f.a);
    expect(f.opened).toEqual([]);
    expect(f.said).toEqual(["info: Not opened: a.bin (binary). Ada lists 1 of the 900 changed files."]);
  });
});
