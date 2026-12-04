import http from "node:http";
import net from "node:net";
import { afterEach, describe, expect, it, vi } from "vitest";
import { BadResponse, call, callText, EndpointAuthenticationError, Refusal } from "./adad";
import { openEventStream } from "./sse";
import { json, listenFake, type FakeAdad } from "./test/fakeAdad";

const fakes: FakeAdad[] = [];
afterEach(async () => {
  for (const fake of fakes.splice(0)) await fake.close();
});

async function adad(handler: Parameters<typeof listenFake>[0]): Promise<FakeAdad> {
  const fake = await listenFake(handler);
  fakes.push(fake);
  return fake;
}

const task = { id: "t1", project: "p", created_by: "local", objective: "o", criteria: "", state: "draft", revision: 0, created: "", updated: "" };

describe("adad client inside a host that patches http", () => {
  // An editor's extension host may route every request through its own agent, dropping the
  // request's createConnection. Nothing may then leave over any connection but the endpoint's.
  it("sends nothing over a connection that skipped the endpoint handshake", async () => {
    const fake = await adad((_req, res) => json(res, 200, []));
    const received: Buffer[] = [];
    const other = net.createServer((socket) => socket.on("data", (chunk) => received.push(chunk)));
    await new Promise<void>((resolve) => other.listen(0, "127.0.0.1", resolve));
    const port = (other.address() as net.AddressInfo).port;
    const original = http.request;
    const spy = vi.spyOn(http, "request").mockImplementation(((options: http.RequestOptions, callback?: (res: http.IncomingMessage) => void) => {
      const { createConnection: _c, agent: _a, ...rest } = options;
      return original({ ...rest, host: "127.0.0.1", port }, callback);
    }) as typeof http.request);
    try {
      await expect(call(fake.socketPath, { method: "POST", path: "/v1/tasks", body: { objective: "secret" } })).rejects.toBeInstanceOf(EndpointAuthenticationError);
      await expect(callText(fake.socketPath, "/v1/checks/c1/log", 1024)).rejects.toBeInstanceOf(EndpointAuthenticationError);
      const messages: unknown[] = [];
      const stream = openEventStream({ socketPath: fake.socketPath, attemptId: "at1", onMessage: (m) => messages.push(m) });
      await new Promise((resolve) => setTimeout(resolve, 300));
      stream.close();
      expect(messages).toEqual([{ type: "status", status: "unreachable", code: "endpoint_authentication_failed" }]);
      expect(Buffer.concat(received).toString()).toBe("");
      expect(fake.requests).toHaveLength(0);
    } finally {
      spy.mockRestore();
      await new Promise((resolve) => other.close(resolve));
    }
  });

  it("still reaches adad when the host's agent keeps the request's own agent for a direct connection", async () => {
    const fake = await adad((_req, res) => json(res, 200, []));
    const original = http.request;
    const spy = vi.spyOn(http, "request").mockImplementation(((options: http.RequestOptions, callback?: (res: http.IncomingMessage) => void) => {
      const { createConnection: _c, ...rest } = options;
      return original(rest, callback);
    }) as typeof http.request);
    try {
      expect(await call(fake.socketPath, { method: "GET", path: "/v1/tasks" })).toEqual([]);
    } finally {
      spy.mockRestore();
    }
  });
});

describe("adad client", () => {
  it("rejects a listing larger than the limit as bad_response, counted in wire bytes", async () => {
    const tasks = Array.from({ length: 40 }, (_, i) => ({ ...task, id: `t${i}`, objective: "ééééééééééé" }));
    const fake = await adad((_req, res) => json(res, 200, tasks));
    const wire = Buffer.byteLength(JSON.stringify(tasks));
    const error = await call(fake.socketPath, { method: "GET", path: "/v1/tasks", limit: wire - 1 }).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(BadResponse);
    expect((error as BadResponse).code).toBe("bad_response");
    expect((error as Error).message).toContain("bytes");
    // The same body one byte under the limit in characters but over it in bytes is still refused.
    const characters = JSON.stringify(tasks).length;
    expect(characters).toBeLessThan(wire);
    const over = await call(fake.socketPath, { method: "GET", path: "/v1/tasks", limit: characters }).catch((e: unknown) => e);
    expect(over).toBeInstanceOf(BadResponse);
    expect(await call(fake.socketPath, { method: "GET", path: "/v1/tasks", limit: wire })).toEqual(tasks);
  });

  it("rejects a 2xx whose body is not JSON, or is empty, as bad_response", async () => {
    const fake = await adad((req, res) => {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(req.url === "/v1/tasks" ? "[{" : "");
    });
    const malformed = await call(fake.socketPath, { method: "GET", path: "/v1/tasks" }).catch((e: unknown) => e);
    expect(malformed).toBeInstanceOf(BadResponse);
    const empty = await call(fake.socketPath, { method: "GET", path: "/v1/tasks/t1" }).catch((e: unknown) => e);
    expect(empty).toBeInstanceOf(BadResponse);
    expect(await call(fake.socketPath, { method: "POST", path: "/v1/coordinator/stop", emptyOk: true })).toBeNull();
  });

  it("rejects a body that ends before it is complete as bad_response", async () => {
    const fake = await adad((_req, res) => {
      res.writeHead(200, { "Content-Type": "application/json", "Content-Length": "4096" });
      res.write("[");
      setTimeout(() => res.destroy(), 10);
    });
    const error = await call(fake.socketPath, { method: "GET", path: "/v1/tasks" }).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(BadResponse);
    expect(error).not.toBeNull();
  });

  it("keeps the server's request_id on an internal refusal", async () => {
    const fake = await adad((_req, res) => json(res, 500, { error: "internal", message: "internal error", request_id: "req-9" }));
    const error = await call(fake.socketPath, { method: "GET", path: "/v1/tasks" }).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(Refusal);
    expect((error as Refusal).code).toBe("internal");
    expect((error as Refusal).requestId).toBe("req-9");
    const plain = await adad((_req, res) => json(res, 404, { error: "not_found", message: "not found" }));
    const refusal = (await call(plain.socketPath, { method: "GET", path: "/v1/tasks/t9" }).catch((e: unknown) => e)) as Refusal;
    expect(refusal.requestId).toBeUndefined();
  });
});
