import type http from "node:http";
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import type { StreamMessage } from "../../ui/src/client/api";
import { createDispatcher, desktopMethods, editorMethods, type Caller, type Dispatcher } from "./dispatcher";
import { json, listenFake, until, type FakeAdad } from "./test/fakeAdad";

const fakes: FakeAdad[] = [];
const dispatchers: Dispatcher<Caller>[] = [];
afterEach(async () => {
  for (const d of dispatchers.splice(0)) d.close();
  for (const fake of fakes.splice(0)) await fake.close();
});

function caller(id: string): Caller & { pushed: [string, StreamMessage][] } {
  const pushed: [string, StreamMessage][] = [];
  return { id, pushed, push: (subId, message) => pushed.push([subId, message]), alive: () => true };
}

async function dispatcherTo(handler: (req: http.IncomingMessage, res: http.ServerResponse) => void, allow: ReadonlySet<string>, chooseFolder?: (c: Caller, title: string) => Promise<string | null>): Promise<{ fake: FakeAdad; dispatcher: Dispatcher<Caller> }> {
  const fake = await listenFake(handler);
  fakes.push(fake);
  const dispatcher = createDispatcher<Caller>({ socketPath: fake.socketPath, allow, chooseFolder });
  dispatchers.push(dispatcher);
  return { fake, dispatcher };
}

const folder = process.platform === "win32" ? "C:\\work\\repo" : "/work/repo";

describe("the dispatcher's allowlist", () => {
  it("refuses a method off the caller's allowlist before any request reaches adad", async () => {
    const { fake, dispatcher } = await dispatcherTo((_req, res) => json(res, 200, []), editorMethods);
    for (const [method, args] of [["stop", [0]], ["stopCounts", []], ["finishQuit", []], ["listener", []], ["createAccount", [{ name: "x", password_allowed: false }]], ["setMember", ["p1", "a1", "owner"]], ["addImportRoot", []], ["listSessions", []], ["installDnsToken", ["0".repeat(32)]]] as const) {
      const result = await dispatcher.handle(caller("a"), method, [...args]);
      expect(result, method).toEqual({ ok: false, error: { code: "method_refused", status: 0, message: `${method} is not offered here` } });
    }
    expect(fake.requests).toHaveLength(0);
  });

  it("refuses a method off the allowlist before looking for a path in its arguments", async () => {
    const { fake, dispatcher } = await dispatcherTo((_req, res) => json(res, 200, []), editorMethods);
    expect(await dispatcher.handle(caller("a"), "importFromRoot", [{ path: folder }])).toEqual({ ok: false, error: { code: "method_refused", status: 0, message: "importFromRoot is not offered here" } });
    expect(fake.requests).toHaveLength(0);
  });

  it("keeps an accepted stop to the caller that asked, so only it may finish quitting", async () => {
    const fake = await listenFake((_req, res) => json(res, 202, { stopping: true }));
    fakes.push(fake);
    let finished = 0;
    const dispatcher = createDispatcher<Caller>({ socketPath: fake.socketPath, allow: desktopMethods, finishQuit: async () => { finished++; } });
    dispatchers.push(dispatcher);
    expect((await dispatcher.handle(caller("a"), "stop", [0])).ok).toBe(true);
    expect((await dispatcher.handle(caller("b"), "finishQuit", [])).ok).toBe(false);
    expect(finished).toBe(0);
    dispatcher.drop("a");
    expect(await dispatcher.handle(caller("a"), "finishQuit", [])).toEqual({ ok: true, value: null });
    expect(finished).toBe(1);
  });

  it("still names an unknown method as one", async () => {
    const { fake, dispatcher } = await dispatcherTo((_req, res) => json(res, 200, []), desktopMethods);
    expect(await dispatcher.handle(caller("a"), "rm", [])).toEqual({ ok: false, error: { code: "malformed_call", status: 0, message: "unknown method rm" } });
    expect(fake.requests).toHaveLength(0);
  });

  it("lets the editor list projects and open and close an attempt's event stream", async () => {
    const { fake, dispatcher } = await dispatcherTo((req, res) => {
      if (req.url === "/v1/projects") return json(res, 200, [{ id: "p1" }]);
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      res.write('id: 1\nevent: accepted\ndata: {"ok":true}\n\n');
    }, editorMethods);
    const c = caller("a");
    expect(await dispatcher.handle(c, "listProjects", [])).toEqual({ ok: true, value: [{ id: "p1" }] });
    expect(await dispatcher.handle(c, "subscribe", ["s1", "at1"])).toEqual({ ok: true, value: null });
    await until(() => c.pushed.length > 0, "the first event");
    expect(c.pushed[0]?.[0]).toBe("s1");
    expect(await dispatcher.handle(c, "unsubscribe", ["s1"])).toEqual({ ok: true, value: null });
    expect(fake.requests.map((r) => r.url)).toEqual(["/v1/projects", "/v1/attempts/at1/events"]);
  });

  it("offers the desktop every method the editor has, and the editor none the desktop lacks", () => {
    for (const method of editorMethods) expect(desktopMethods.has(method), method).toBe(true);
    for (const method of ["stop", "stopCounts", "finishQuit", "listener", "setListener", "installListenerCertificate", "installDnsToken", "removeDnsToken", "createAccount", "updateAccount", "removeAccount", "issueEnrollmentCode", "recoverAccount", "listSessions", "revokeSession", "members", "setMember", "removeMember", "setDefaultMode", "importRoots", "browseRoot", "inspectInRoot", "importFromRoot", "allImportRoots", "addImportRoot", "removeImportRoot", "grantImportRoot", "revokeImportRoot"]) {
      expect(editorMethods.has(method), method).toBe(false);
    }
  });
});

describe("reading a task's files", () => {
  it("refuses lone surrogates before encoding paths but sends valid pairs intact", async () => {
    for (const allow of [editorMethods, desktopMethods]) {
      const { fake, dispatcher } = await dispatcherTo((_req, res) => json(res, 200, {}), allow);
      const c = caller("a");
      for (const path of ["src/\uD800", "src/\uDC00.txt"]) {
        expect(await dispatcher.handle(c, "files", ["t1", path])).toMatchObject({ ok: false, error: { code: "malformed_call" } });
        if (allow === desktopMethods) {
          expect(await dispatcher.handle(c, "browseRoot", ["r1", path])).toMatchObject({ ok: false, error: { code: "malformed_call" } });
        }
      }
      expect(fake.requests).toHaveLength(0);
      expect((await dispatcher.handle(c, "files", ["t1", "src/\uD83D\uDE80.txt", "base"])).ok).toBe(true);
      expect(fake.requests.map((r) => r.url)).toEqual(["/v1/tasks/t1/files?path=src%2F%F0%9F%9A%80.txt&at=base"]);
    }
  });

  it("reads a path at the agent-changes commit, or at the base when asked, and refuses any other side before a request", async () => {
    const { fake, dispatcher } = await dispatcherTo((_req, res) => json(res, 200, { type: "blob" }), editorMethods);
    const c = caller("a");
    expect((await dispatcher.handle(c, "files", ["t1", "src/a b.ts"])).ok).toBe(true);
    expect((await dispatcher.handle(c, "files", ["t1", "src/a b.ts", "base"])).ok).toBe(true);
    for (const args of [["t1", "a", "tip"], ["t1", "a", ""], ["t1", "a", null], ["t1", "a", "base", "x"]]) {
      expect((await dispatcher.handle(c, "files", args)).ok, JSON.stringify(args)).toBe(false);
    }
    expect(fake.requests.map((r) => r.url)).toEqual(["/v1/tasks/t1/files?path=src%2Fa%20b.ts", "/v1/tasks/t1/files?path=src%2Fa%20b.ts&at=base"]);
  });
});

describe("per-caller state", () => {
  it("keeps a chosen folder to the caller that chose it", async () => {
    const { fake, dispatcher } = await dispatcherTo((_req, res) => json(res, 200, { blockers: [] }), desktopMethods, async () => folder);
    const chosen = await dispatcher.handle(caller("a"), "chooseFolder", []);
    expect(chosen.ok).toBe(true);
    const handle = (chosen as { ok: true; value: { handle: string } }).value.handle;
    expect((await dispatcher.handle(caller("b"), "inspectFolder", [handle])).ok).toBe(false);
    expect((await dispatcher.handle(caller("a"), "inspectFolder", [handle])).ok).toBe(true);
    expect(fake.requests).toHaveLength(1);
  });

  it("closes a caller's streams when it is dropped, and only that caller's", async () => {
    let closed = 0;
    const { dispatcher } = await dispatcherTo((_req, res) => {
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      res.write('id: 1\nevent: accepted\ndata: {"ok":true}\n\n');
      res.on("close", () => closed++);
    }, desktopMethods);
    const a = caller("a");
    const b = caller("b");
    await dispatcher.handle(a, "subscribe", ["s1", "at1"]);
    await dispatcher.handle(b, "subscribe", ["s1", "at1"]);
    await until(() => a.pushed.length > 0 && b.pushed.length > 0, "both streams open");
    dispatcher.drop("a");
    await until(() => closed === 1, "a stream closed");
    expect(await dispatcher.handle(a, "unsubscribe", ["s1"])).toMatchObject({ ok: false });
    expect(await dispatcher.handle(b, "unsubscribe", ["s1"])).toEqual({ ok: true, value: null });
  });
});

describe("the package", () => {
  it("imports nothing from electron", () => {
    const dir = path.dirname(new URL(import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1"));
    const files = readdirSync(dir, { recursive: true, encoding: "utf8" }).filter((f) => f.endsWith(".ts"));
    expect(files.length).toBeGreaterThan(5);
    for (const file of files) {
      const text = readFileSync(path.join(dir, file), "utf8");
      expect(/\bfrom\s+["']electron["']|require\(\s*["']electron["']\s*\)|import\(\s*["']electron["']\s*\)/.test(text), file).toBe(false);
    }
  });
});
