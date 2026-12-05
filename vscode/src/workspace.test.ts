import { describe, expect, it } from "vitest";
import type { BridgeResult, Capabilities, Task } from "../../ui/src/client/api";
import { cancelTask, chooseWorkspaceFolder, followTask, modeChoices, startTask, type Actions, type PickItem } from "./workspace";

// The editor's workspace actions on the extension's side: the folder an import may take is one of
// the workspace's own local folders, picked in VS Code; a start from the command palette offers
// readonly first and never preselects yolo; cancel offers only what can be cancelled.

const folder = (name: string, scheme: string, fsPath: string, authority = "") => ({ name, uri: { scheme, authority, fsPath } });

type Offered = { title: string; labels: string[]; active: number | undefined };
function picker(choose: (items: PickItem<unknown>[]) => number | undefined) {
  const offered: Offered[] = [];
  return {
    offered,
    pick: async <T,>(items: PickItem<T>[], options: { title: string; placeholder: string; active?: number }): Promise<T | undefined> => {
      offered.push({ title: options.title, labels: items.map((i) => i.label), active: options.active });
      const n = choose(items as PickItem<unknown>[]);
      return n === undefined ? undefined : items[n]!.value;
    },
  };
}

describe("choosing a workspace folder to import", () => {
  it("offers the workspace's local folders and answers the picked one's path", async () => {
    const p = picker((items) => items.length - 1);
    const warned: string[] = [];
    const chosen = await chooseWorkspaceFolder([folder("app", "file", "/w/app"), folder("remote", "vscode-remote", "/r"), folder("lib", "file", "/w/lib")], p.pick, (m) => warned.push(m));
    expect(chosen).toBe("/w/lib");
    expect(p.offered[0]!.labels).toEqual(["app", "lib"]);
    expect(warned).toEqual([]);
  });

  it("refuses a workspace with no local folder, or none at all, without a pick", async () => {
    for (const folders of [[folder("remote", "vscode-remote", "/r"), folder("virtual", "vscode-vfs", "/v"), folder("share", "file", "\\\\server\\share", "server")], [], undefined]) {
      const p = picker(() => 0);
      const warned: string[] = [];
      expect(await chooseWorkspaceFolder(folders, p.pick, (m) => warned.push(m))).toBeNull();
      expect(p.offered).toEqual([]);
      expect(warned).toHaveLength(1);
      if (folders?.length) expect(warned[0]).toMatch(/network shares/);
    }
  });

  it("leaves a network share among local folders out of the pick", async () => {
    const p = picker(() => 0);
    await chooseWorkspaceFolder([folder("share", "file", "\\\\server\\share", "server"), folder("app", "file", "/w/app")], p.pick, () => {});
    expect(p.offered[0]!.labels).toEqual(["app"]);
  });

  it("answers null when the user dismisses the pick", async () => {
    const p = picker(() => undefined);
    expect(await chooseWorkspaceFolder([folder("app", "file", "/w/app")], p.pick, () => {})).toBeNull();
  });
});

function matrix(modes: [string, boolean][]): Capabilities {
  return {
    engine: "e",
    recorded: "r",
    checks: { status: "unsandboxed", detail: "" },
    backends: [{ backend: "fake", cli_version: "1", observed: "", installed: { available: true, version: "1" }, efforts: [], options: [], models: [], modes: modes.map(([mode, offered]) => ({ mode, offered })) }],
  };
}

describe("the modes a start from the palette offers", () => {
  it("puts readonly first and preselects it, with yolo last", () => {
    const choice = modeChoices(matrix([["yolo", true], ["auto", true], ["readonly", true]]));
    expect(choice.items.map((i) => i.value)).toEqual(["readonly", "auto", "yolo"]);
    expect(choice.active).toBe(0);
  });

  it("offers only the modes the backend offers, and never preselects yolo", () => {
    expect(modeChoices(matrix([["readonly", false], ["auto", true], ["yolo", true]]))).toMatchObject({ active: undefined });
    expect(modeChoices(matrix([["yolo", true]])).active).toBeUndefined();
    expect(modeChoices(matrix([["readonly", true], ["yolo", false]])).items.map((i) => i.value)).toEqual(["readonly"]);
  });

  it("offers the three modes with readonly preselected when the matrix is unknown", () => {
    const choice = modeChoices(null);
    expect(choice.items.map((i) => i.value)).toEqual(["readonly", "auto", "yolo"]);
    expect(choice.active).toBe(0);
  });
});

const task = (id: string, state: Task["state"], attempt: Task["attempt"] = null): Task => ({ id, project: "p", created_by: "o", objective: `do ${id}`, criteria: "", state, revision: 3, created: "", updated: "", attempt });

function actions(tasks: Task[], options: { trusted?: boolean; choose?: (items: PickItem<unknown>[]) => number | undefined; refuse?: string; confirm?: boolean } = {}) {
  const calls: { method: string; args: unknown[] }[] = [];
  const said: string[] = [];
  const followed: string[] = [];
  const p = picker(options.choose ?? ((items) => 0));
  const a: Actions = {
    call: async (method, args): Promise<BridgeResult<unknown>> => {
      calls.push({ method, args });
      if (method === options.refuse) return { ok: false, error: { code: "stale_revision", status: 409, message: "the task changed" } };
      if (method === "listTasks") return { ok: true, value: tasks };
      if (method === "capabilities") return { ok: true, value: matrix([["readonly", true], ["auto", true], ["yolo", true]]) };
      return { ok: true, value: { id: args[0] } };
    },
    pick: p.pick,
    trusted: () => options.trusted ?? true,
    info: (m) => said.push(`info: ${m}`),
    error: (m) => said.push(`error: ${m}`),
    follow: (id) => followed.push(id),
    confirm: async (message) => {
      said.push(`confirm: ${message}`);
      return options.confirm ?? false;
    },
  };
  return { a, calls, said, followed, offered: p.offered };
}

describe("starting a task from the palette", () => {
  it("offers the ready tasks, then the modes with readonly preselected, starts the choice and follows it", async () => {
    const t = actions([task("t1", "draft"), task("t2", "ready"), task("t3", "running")]);
    await startTask(t.a);
    expect(t.offered[0]!.labels).toEqual(["do t2"]);
    expect(t.offered[1]).toMatchObject({ labels: ["readonly", "auto", "yolo"], active: 0 });
    expect(t.calls.at(-1)).toEqual({ method: "start", args: ["t2", 3, { backend: "fake", model: "", effort: "", mode: "readonly" }] });
    expect(t.followed).toEqual(["t2"]);
  });

  it("asks before a start with yolo, and starts only on a yes", async () => {
    for (const yes of [false, true]) {
      let n = 0;
      const t = actions([task("t2", "ready")], { choose: (items) => (n++ === 0 ? 0 : items.length - 1), confirm: yes });
      await startTask(t.a);
      expect(t.said).toEqual([expect.stringMatching(/^confirm: .*any tool as you/)]);
      expect(t.calls.some((c) => c.method === "start")).toBe(yes);
    }
    const plain = actions([task("t2", "ready")]);
    await startTask(plain.a);
    expect(plain.said).toEqual([]);
  });

  it("starts nothing when a pick is dismissed", async () => {
    for (const dismissAt of [0, 1]) {
      let n = 0;
      const t = actions([task("t2", "ready")], { choose: () => (n++ === dismissAt ? undefined : 0) });
      await startTask(t.a);
      expect(t.calls.map((c) => c.method)).not.toContain("start");
      expect(t.followed).toEqual([]);
    }
  });

  it("refuses in Restricted Mode before any call", async () => {
    const t = actions([task("t2", "ready")], { trusted: false });
    await startTask(t.a);
    expect(t.calls).toEqual([]);
    expect(t.said).toEqual([expect.stringMatching(/^error: .*Restricted Mode/)]);
  });

  it("says so when no task is ready, and shows adad's refusal of a start", async () => {
    const none = actions([task("t1", "draft")]);
    await startTask(none.a);
    expect(none.offered).toEqual([]);
    expect(none.said).toEqual([expect.stringMatching(/^info: /)]);
    const refused = actions([task("t2", "ready")], { refuse: "start" });
    await startTask(refused.a);
    expect(refused.said).toEqual(["error: Ada could not start the task: the task changed"]);
    expect(refused.followed).toEqual([]);
  });
});

describe("cancelling and following a task from the palette", () => {
  it("offers only the tasks that can be cancelled, cancels the choice and follows it", async () => {
    const pending = { id: "a4", state: "pending" };
    const t = actions([task("t1", "ready"), task("t2", "running"), task("t3", "verifying"), task("t4", "preparing", pending), task("t5", "accepted")], { choose: (items) => items.length - 1 });
    await cancelTask(t.a);
    expect(t.offered[0]!.labels).toEqual(["do t2", "do t3", "do t4"]);
    expect(t.calls.at(-1)).toEqual({ method: "cancel", args: ["t4", 3] });
    expect(t.followed).toEqual(["t4"]);
  });

  it("is allowed in Restricted Mode, and says so when nothing runs", async () => {
    const t = actions([task("t1", "ready")], { trusted: false });
    await cancelTask(t.a);
    expect(t.said).toEqual([expect.stringMatching(/^info: /)]);
  });

  it("follows any task the user picks", async () => {
    const t = actions([task("t1", "ready"), task("t2", "accepted")], { choose: () => 1 });
    await followTask(t.a);
    expect(t.offered[0]!.labels).toEqual(["do t1", "do t2"]);
    expect(t.followed).toEqual(["t2"]);
  });
});
