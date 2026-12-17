import { expect, it, vi } from "vitest";
import net from "node:net";
import { createHmac, randomBytes, randomUUID } from "node:crypto";
import { execFile } from "node:child_process";
import { constants } from "node:fs";
import { chmod, mkdtemp, mkdir, open, readFile, rm, symlink, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { call, endpoint, findOrStart, ownerOnlyDirectory, ownerOnlyToken, probeCoordinator } from "./adad";
import { openEventStream } from "./sse";

async function peer(mode: string, beforeProof?: () => void) {
  const stateDir = await mkdtemp(path.join(os.tmpdir(), "ada-auth-"));
  await mkdir(path.join(stateDir, "run"));
  const key = randomBytes(32);
  await writeFile(path.join(stateDir, "adad.token"), key, { mode: 0o600 });
  const config = { stateDir, name: `auth-${randomUUID()}`, binary: "never-spawn", args: [] };
  const socketPath = endpoint(config, process.platform, "S-1-5-21-1");
  const sockets = new Set<net.Socket>();
  let payload = "";
  const nonces: string[] = [];
  const server = net.createServer((socket) => {
    sockets.add(socket);
    socket.on("error", () => {});
    let authenticated = false;
    let input = "";
    let timer: ReturnType<typeof setInterval> | undefined;
    socket.on("close", () => { sockets.delete(socket); clearInterval(timer); });
    socket.on("data", (chunk) => {
      if (authenticated) {
        payload += chunk.toString();
        if ((mode === "slow" || mode === "good") && payload.includes("\r\n\r\n")) socket.end("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n[]");
        if (mode === "http-trickle" && !timer) {
          socket.write("HTTP/1.1 200 OK\r\nX-Trickle: ");
          timer = setInterval(() => socket.write("a"), 20);
        }
        return;
      }
      input += chunk.toString();
      if (!input.includes("\n")) return;
      const match = /^ADANEXT1 ([a-f0-9]{64})\n$/.exec(input);
      if (!match) { socket.destroy(); return; }
      nonces.push(match[1]!);
      authenticated = true;
      if (mode === "silent") return;
      if (mode === "trickle") { timer = setInterval(() => socket.write("a"), 20); return; }
      if (mode === "eof") { socket.end(); return; }
      if (mode === "malformed") {
        socket.write(Buffer.concat([Buffer.alloc(64, 0xe1), Buffer.from("\n")]));
        return;
      }
      const proof = createHmac("sha256", mode === "wrong" ? randomBytes(32) : key).update("adanext-endpoint-v1").update(Buffer.from(match[1]!, "hex")).digest("hex");
      beforeProof?.();
      if (mode === "slow") timer = setTimeout(() => socket.write(proof + "\n"), 750);
      else socket.write(proof + "\n");
    });
  });
  await new Promise<void>((resolve, reject) => { server.once("error", reject); server.listen(socketPath, resolve); });
  return { config, socketPath, nonces, payload: () => payload, connected: () => sockets.size, close: async () => {
    for (const socket of sockets) socket.destroy();
    await new Promise<void>((resolve) => server.close(() => resolve()));
    await rm(stateDir, { recursive: true, force: true });
  } };
}

it("accepts a slow valid proof on the default probe without a second connection", async () => {
  const fake = await peer("slow");
  try {
    await expect(probeCoordinator(fake.socketPath)).resolves.toBe(true);
    expect(fake.nonces.length).toBe(1);
    expect(fake.payload()).toMatch(/^GET \/v1\/tasks /);
  } finally { await fake.close(); }
});

for (const mode of ["good", "wrong"]) {
  it(`rejects a late ${mode} proof even when the timer has not run yet`, async () => {
    // Let the socket callback run first, with monotonic time already past the caller's deadline.
    const clock = vi.spyOn(performance, "now").mockReturnValue(0);
    const fake = await peer(mode, () => clock.mockReturnValue(1_001));
    const spawn = vi.fn(async () => ({ exited: new Promise<never>(() => {}) }));
    const probe = vi.fn(probeCoordinator).mockResolvedValueOnce(false);
    try {
      await expect(findOrStart(fake.config, fake.socketPath, { probe, spawn, now: Date.now, sleep: async () => { throw new Error("unexpected retry"); } }, 1_000))
        .rejects.toMatchObject({ code: "endpoint_handshake_timeout" });
      expect(probe).toHaveBeenCalledTimes(2);
      expect(spawn).toHaveBeenCalledOnce();
      expect(fake.nonces).toHaveLength(1);
      await vi.waitFor(() => expect(fake.connected()).toBe(0));
      expect(fake.payload()).toBe("");
    } finally { clock.mockRestore(); await fake.close(); }
  });
}

it("reports an absent listener even when its state directory is gone", async () => {
  const fake = await peer("good");
  await fake.close();
  await expect(probeCoordinator(fake.socketPath)).resolves.toBe(false);
});

it("still launches on an absent listener reported before an overdue timer runs", async () => {
  const fake = await peer("good");
  await fake.close();
  const spawn = vi.fn(async () => ({ exited: new Promise<never>(() => {}) }));
  const probe = vi.fn(probeCoordinator).mockResolvedValue(true).mockImplementationOnce(probeCoordinator);
  const clock = vi.spyOn(performance, "now").mockReturnValue(0);
  try {
    const discovery = findOrStart(fake.config, fake.socketPath, { probe, spawn, now: Date.now, sleep: async () => { throw new Error("unexpected retry"); } });
    clock.mockReturnValue(5_001);
    await discovery;
    expect(await probe.mock.results[0]!.value).toBe(false);
    expect(spawn).toHaveBeenCalledOnce();
    expect(probe).toHaveBeenCalledTimes(2);
  } finally { clock.mockRestore(); }
});

it("stops on a handshake timeout even after launching once", async () => {
  const fake = await peer("silent");
  const spawn = vi.fn(async () => ({ exited: new Promise<never>(() => {}) }));
  const probe = vi.fn(probeCoordinator).mockResolvedValueOnce(false);
  try {
    await expect(findOrStart(fake.config, fake.socketPath, { probe, spawn, now: Date.now, sleep: async () => { throw new Error("unexpected retry"); } }, 200))
      .rejects.toMatchObject({ code: "endpoint_handshake_timeout" });
    expect(probe).toHaveBeenCalledTimes(2);
    expect(spawn).toHaveBeenCalledOnce();
    expect(fake.payload()).toBe("");
  } finally { await fake.close(); }
});

it("refuses EOF before proof without sending HTTP or launching", async () => {
  const fake = await peer("eof");
  const spawn = vi.fn(async () => ({ exited: new Promise<never>(() => {}) }));
  try {
    await expect(findOrStart(fake.config, fake.socketPath, { probe: probeCoordinator, spawn, now: Date.now, sleep: async () => {} }))
      .rejects.toMatchObject({ code: "endpoint_authentication_failed" });
    expect(spawn).not.toHaveBeenCalled();
    expect(fake.payload()).toBe("");
    expect(fake.nonces.length).toBe(1);
  } finally { await fake.close(); }
});

it("refuses a real wrong-key endpoint before HTTP and never spawns, including SSE", async () => {
  const fake = await peer("wrong");
  const spawn = vi.fn(async () => ({ exited: new Promise<never>(() => {}) }));
  try {
    await expect(findOrStart(fake.config, fake.socketPath, { probe: probeCoordinator, spawn, now: Date.now, sleep: async () => {} })).rejects.toThrow("endpoint authentication failed");
    await expect(call(fake.socketPath, { method: "POST", path: "/secret", body: { secret: "must not be sent" } })).rejects.toThrow("endpoint authentication failed");
    let status = "";
    const unavailable = vi.fn(async () => {});
    const stream = openEventStream({ socketPath: fake.socketPath, attemptId: "a", onUnavailable: unavailable, onMessage: (m) => { if (m.type === "status") status = m.code ?? ""; } });
    try { await vi.waitFor(() => expect(status).toBe("endpoint_authentication_failed")); } finally { stream.close(); }
    expect(unavailable).not.toHaveBeenCalled();
    expect(spawn).not.toHaveBeenCalled();
    expect(fake.payload()).toBe("");
    expect(new Set(fake.nonces).size).toBe(3);
  } finally { await fake.close(); }
});

it("refuses non-ASCII proof bytes as endpoint authentication failure", async () => {
  const fake = await peer("malformed");
  try {
    await expect(call(fake.socketPath, { method: "GET", path: "/v1/tasks", timeoutMs: 300 })).rejects.toThrow("endpoint authentication failed");
    expect(fake.payload()).toBe("");
  } finally { await fake.close(); }
});

for (const mode of ["silent", "trickle", "http-silent", "http-trickle"]) {
  it(`bounds a real ${mode} endpoint with an absolute probe deadline and never spawns`, async () => {
    const fake = await peer(mode);
    const spawn = vi.fn(async () => ({ exited: new Promise<never>(() => {}) }));
    const start = Date.now();
    try {
      const error = mode.startsWith("http-")
        ? { code: "ETIMEDOUT", message: "adad did not answer in time" }
        : { code: "endpoint_handshake_timeout", message: "endpoint handshake timed out" };
      await expect(findOrStart(fake.config, fake.socketPath, { probe: probeCoordinator, spawn, now: Date.now, sleep: async () => {} }, 200)).rejects.toMatchObject(error);
      expect(Date.now() - start).toBeLessThan(1000);
      expect(Date.now() - start).toBeGreaterThanOrEqual(100);
      expect(spawn).not.toHaveBeenCalled();
      await vi.waitFor(() => expect(fake.connected()).toBe(0));
      if (!mode.startsWith("http-")) expect(fake.payload()).toBe("");
    } finally { await fake.close(); }
  });
}

it("trusts a token only in the user's own 0700 directory", () => {
  const dir = (mode: number, uid = 501, directory = true) => ({ isDirectory: () => directory, uid, mode });
  expect(ownerOnlyDirectory(dir(0o40700), 501)).toBe(true);
  expect(ownerOnlyDirectory(dir(0o40750), 501)).toBe(false);
  expect(ownerOnlyDirectory(dir(0o40755), 501)).toBe(false);
  expect(ownerOnlyDirectory(dir(0o40700, 0), 501)).toBe(false);
  expect(ownerOnlyDirectory(dir(0o120700, 501, false), 501)).toBe(false);
  expect(ownerOnlyDirectory(dir(0o40700), undefined)).toBe(false);
});

it.skipIf(process.platform === "win32")("refuses a token whose directory another account can read, before the handshake", async () => {
  const fake = await peer("good");
  try {
    await chmod(fake.config.stateDir, 0o750);
    await expect(call(fake.socketPath, { method: "GET", path: "/v1/tasks", timeoutMs: 300 })).rejects.toThrow("endpoint authentication failed");
    expect(fake.nonces).toHaveLength(0);
    expect(fake.payload()).toBe("");
  } finally { await fake.close(); }
});

it("trusts only a regular 0600 token the user owns", () => {
  const file = (mode: number, uid = 501, regular = true) => ({ isFile: () => regular, uid, mode });
  expect(ownerOnlyToken(file(0o100600), 501)).toBe(true);
  expect(ownerOnlyToken(file(0o100640), 501)).toBe(false);
  expect(ownerOnlyToken(file(0o100600, 0), 501)).toBe(false);
  expect(ownerOnlyToken(file(0o010600, 501, false), 501)).toBe(false);
  expect(ownerOnlyToken(file(0o100600), undefined)).toBe(false);
});

for (const kind of ["a link", "a FIFO", "readable by the group"]) {
  it.skipIf(process.platform === "win32")(`refuses a token that is ${kind}, before the handshake`, async () => {
    const fake = await peer("good");
    const token = path.join(fake.config.stateDir, "adad.token");
    try {
      if (kind === "a link") {
        const other = path.join(fake.config.stateDir, "key");
        await writeFile(other, await readFile(token), { mode: 0o600 });
        await rm(token);
        await symlink(other, token);
      } else if (kind === "a FIFO") {
        await rm(token);
        await promisify(execFile)("mkfifo", ["-m", "600", token]);
      } else {
        await chmod(token, 0o640);
      }
      // The connection's own 5 s deadline would also refuse a token read that waits.
      const start = Date.now();
      await expect(call(fake.socketPath, { method: "GET", path: "/v1/tasks", timeoutMs: 10_000 })).rejects.toThrow("endpoint authentication failed");
      expect(Date.now() - start).toBeLessThan(3000);
      expect(fake.nonces).toHaveLength(0);
    } finally {
      // A writer releases an open that waits on the FIFO.
      if (kind === "a FIFO") await open(token, constants.O_WRONLY | constants.O_NONBLOCK).then((w) => w.close(), () => {});
      await fake.close();
    }
  }, 10_000);
}
