import { afterEach, describe, expect, it } from "vitest";
import { AdaError, type StreamMessage } from "../api";
import { createWebviewClient, hasWebview } from "./webview";

// The editor's adapter: each call goes to the extension as a postMessage and its answer comes
// back as a message event; events arrive keyed by the subscription id. Anything else is ignored.

type Posted = { type: string; id: number; method: string; args: unknown[] };

function host() {
  const posted: Posted[] = [];
  const loaded: unknown[] = [];
  const target = new EventTarget();
  return {
    posted,
    loaded,
    target,
    // The page's start goes to loaded, its calls to posted.
    api: { postMessage: (message: unknown) => { ((message as Posted).type === "loaded" ? loaded : posted).push(message as Posted); } },
    send: (data: unknown) => target.dispatchEvent(new MessageEvent("message", { data })),
  };
}

async function settle(): Promise<void> {
  for (let i = 0; i < 4; i++) await Promise.resolve();
}

afterEach(() => {
  delete (globalThis as { acquireVsCodeApi?: unknown }).acquireVsCodeApi;
  delete (globalThis as { adanextQuery?: unknown }).adanextQuery;
});

describe("the webview adapter", () => {
  it("is chosen only inside a webview", () => {
    expect(hasWebview()).toBe(false);
    (globalThis as { acquireVsCodeApi?: unknown }).acquireVsCodeApi = () => ({ postMessage() {} });
    expect(hasWebview()).toBe(true);
  });

  it("is chosen in a JetBrains IDE's panel too, where each message goes as JSON through the plugin's query function", async () => {
    const queries: { request: string; persistent?: boolean }[] = [];
    (globalThis as { adanextQuery?: unknown }).adanextQuery = (query: { request: string }) => { queries.push(query); };
    expect(hasWebview()).toBe(true);
    const client = createWebviewClient();
    expect(client.channel).toBe("editor");
    const tasks = client.listTasks();
    const sent = queries.map((q) => JSON.parse(q.request) as Posted);
    expect(sent).toEqual([{ type: "loaded", page: expect.any(String) }, { type: "call", id: 1, method: "listTasks", args: [] }]);
    expect(queries.every((q) => q.persistent === false)).toBe(true);
    window.dispatchEvent(new MessageEvent("message", { data: { type: "result", id: 1, result: { ok: true, value: [] } } }));
    expect(await tasks).toEqual([]);
  });

  it("drops an answer named for another page, such as the one before a reload", async () => {
    const h = host();
    const client = createWebviewClient(h.api, h.target);
    const page = (h.loaded[0] as { page: string }).page;
    const other = crypto.randomUUID();
    let settled = false;
    const tasks = client.listTasks().then((value) => { settled = true; return value; });
    const id = h.posted[0]!.id;
    h.send({ type: "result", id, result: { ok: true, value: ["old"] }, page: other });
    await settle();
    expect(settled).toBe(false);
    h.send({ type: "result", id, result: { ok: true, value: ["new"] }, page });
    expect(await tasks).toEqual(["new"]);
    // VS Code names no page: its answers are taken as they come.
    const second = client.listTasks();
    h.send({ type: "result", id: h.posted[1]!.id, result: { ok: true, value: [] } });
    expect(await second).toEqual([]);
    // Two pages never share a name.
    const again = host();
    createWebviewClient(again.api, again.target);
    expect((again.loaded[0] as { page: string }).page).not.toBe(page);
  });

  it("posts each call with its own id and resolves it from the matching answer", async () => {
    const h = host();
    const client = createWebviewClient(h.api, h.target);
    expect(client.channel).toBe("editor");
    // The panel hears of the page's start before any call.
    expect(h.loaded).toEqual([{ type: "loaded", page: expect.stringMatching(/^[A-Za-z0-9-]{1,64}$/) }]);
    expect(h.posted).toEqual([]);
    const tasks = client.listTasks();
    const task = client.getTask("t1");
    expect(h.posted.map((p) => [p.type, p.method, p.args])).toEqual([["call", "listTasks", []], ["call", "getTask", ["t1"]]]);
    expect(h.posted[0]!.id).not.toBe(h.posted[1]!.id);
    h.send({ type: "result", id: h.posted[1]!.id, result: { ok: true, value: { id: "t1" } } });
    h.send({ type: "result", id: h.posted[0]!.id, result: { ok: false, error: { code: "unreachable", status: 0, message: "adad is not running" } } });
    expect(await task).toEqual({ id: "t1" });
    await expect(tasks).rejects.toMatchObject({ code: "unreachable" });
  });

  it("ignores answers for unknown ids, repeated answers and messages of other shapes", async () => {
    const h = host();
    const client = createWebviewClient(h.api, h.target);
    let done = false;
    const tasks = client.listTasks().then((v) => { done = true; return v; });
    const id = h.posted[0]!.id;
    for (const data of [null, "result", { type: "result", id: id + 100, result: { ok: true, value: [] } }, { type: "other", id }, { type: "result", id: String(id), result: { ok: true, value: [] } }]) h.send(data);
    await settle();
    expect(done).toBe(false);
    h.send({ type: "result", id, result: { ok: true, value: ["first"] } });
    h.send({ type: "result", id, result: { ok: true, value: ["second"] } });
    expect(await tasks).toEqual(["first"]);
  });

  it("turns a malformed answer to a known call into a refusal", async () => {
    const h = host();
    const client = createWebviewClient(h.api, h.target);
    const tasks = client.listTasks();
    h.send({ type: "result", id: h.posted[0]!.id, result: { ok: "yes" } });
    const error = await tasks.catch((e: unknown) => e);
    expect(error).toBeInstanceOf(AdaError);
    expect(error).toMatchObject({ code: "bad_answer" });
  });

  it("delivers events to their subscription only, and unsubscribes", async () => {
    const h = host();
    const client = createWebviewClient(h.api, h.target);
    const got: StreamMessage[] = [];
    const stop = client.subscribeEvents("a1", (m) => got.push(m));
    const subscribe = h.posted[0]!;
    expect(subscribe.method).toBe("subscribe");
    const subId = subscribe.args[0] as string;
    expect(subscribe.args[1]).toBe("a1");
    h.send({ type: "result", id: subscribe.id, result: { ok: true, value: null } });
    const message: StreamMessage = { type: "status", status: "connected" };
    h.send({ type: "event", subId, message });
    h.send({ type: "event", subId: "s-other-1", message: { type: "status", status: "reconnecting" } });
    h.send({ type: "event", subId: 7, message });
    await settle();
    expect(got).toEqual([message]);
    stop();
    expect(h.posted.at(-1)).toMatchObject({ type: "call", method: "unsubscribe", args: [subId] });
    h.send({ type: "event", subId, message });
    expect(got).toHaveLength(1);
  });

  it("tells the extension which task the page opened, and nothing for a malformed id", () => {
    const h = host();
    const client = createWebviewClient(h.api, h.target);
    client.taskOpened!("t1");
    client.taskOpened!("not an id");
    expect(h.posted).toEqual([{ type: "opened", taskId: "t1" }]);
  });

  it("refuses the network channel's routes without posting them", async () => {
    const h = host();
    const client = createWebviewClient(h.api, h.target);
    await expect(client.account()).rejects.toMatchObject({ code: "network_only" });
    await expect(client.passwordLogin("a", "b")).rejects.toMatchObject({ code: "network_only" });
    expect(h.posted).toHaveLength(0);
    expect(typeof client.onQuitRequested(() => {})).toBe("function");
  });
});
