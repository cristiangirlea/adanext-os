import { describe, expect, it, vi } from "vitest";
import { connect, type ConnectIO, type Status } from "./connect";
import type { Resolution } from "./resolve";

function io(over: Partial<ConnectIO> & { found?: Resolution } = {}): ConnectIO & { started: [string, string][] } {
  const started: [string, string][] = [];
  return {
    started,
    socket: async () => "/state/run/adad.sock",
    running: async () => false,
    binary: vi.fn((): Resolution => over.found ?? { kind: "binary", binary: "/opt/ada/adad", from: "setting" }),
    start: async (binary, socket) => { started.push([binary, socket]); },
    ...over,
  };
}

async function run(deps: ConnectIO): Promise<{ last: Status; seen: Status[] }> {
  const seen: Status[] = [];
  const last = await connect(deps, (s) => seen.push(s));
  return { last, seen };
}

describe("connecting to the user's adad", () => {
  it("uses a running adad without looking for a binary or starting one", async () => {
    const deps = io({ running: async () => true });
    const { last, seen } = await run(deps);
    expect(last).toEqual({ state: "connected", socket: "/state/run/adad.sock" });
    expect(seen.map((s) => s.state)).toEqual(["connected"]);
    expect(deps.binary).not.toHaveBeenCalled();
    expect(deps.started).toEqual([]);
  });

  it("starts the resolved binary when none runs, reporting starting first", async () => {
    const deps = io();
    const { last, seen } = await run(deps);
    expect(seen.map((s) => s.state)).toEqual(["starting", "connected"]);
    expect(last).toEqual({ state: "connected", socket: "/state/run/adad.sock" });
    expect(deps.started).toEqual([["/opt/ada/adad", "/state/run/adad.sock"]]);
  });

  it("reports not found, and starts nothing, when no binary resolves", async () => {
    const deps = io({ found: { kind: "notFound", reason: "Set adanext.coordinatorPath" } });
    const { last, seen } = await run(deps);
    expect(last).toEqual({ state: "notFound", reason: "Set adanext.coordinatorPath" });
    expect(seen.map((s) => s.state)).toEqual(["notFound"]);
    expect(deps.started).toEqual([]);
  });

  it("reports a failed start or an unknown endpoint with its reason", async () => {
    const failedStart = await run(io({ start: async () => { throw new Error("adad's launcher failed (exit code 1)"); } }));
    expect(failedStart.last).toEqual({ state: "failed", reason: "adad's launcher failed (exit code 1)" });
    const noEndpoint = await run(io({ socket: async () => { throw new Error("LOCALAPPDATA is not set"); } }));
    expect(noEndpoint.last).toEqual({ state: "failed", reason: "LOCALAPPDATA is not set" });
  });
});
