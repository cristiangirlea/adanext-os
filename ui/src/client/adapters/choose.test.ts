import { afterEach, describe, expect, it } from "vitest";
import type { BridgeApi } from "../api";
import { chooseClient } from "./choose";

// The page's choice of adapter: the editor's webview first, then the desktop's bridge, else HTTPS.

const globals = globalThis as { acquireVsCodeApi?: unknown; adanextQuery?: unknown };

afterEach(() => {
  delete globals.acquireVsCodeApi;
  delete globals.adanextQuery;
  delete window.ada;
});

describe("the choice of adapter", () => {
  it("is the editor's inside a webview, even beside a bridge", () => {
    const posted: unknown[] = [];
    globals.acquireVsCodeApi = () => ({ postMessage: (m: unknown) => posted.push(m) });
    window.ada = {} as BridgeApi;
    expect(chooseClient().channel).toBe("editor");
    expect(posted).toEqual([{ type: "loaded", page: expect.any(String) }]);
  });

  it("is the editor's inside a JetBrains IDE's panel", () => {
    globals.adanextQuery = () => {};
    expect(chooseClient().channel).toBe("editor");
  });

  it("is the desktop's with the preload bridge", () => {
    window.ada = {} as BridgeApi;
    expect(chooseClient().channel).toBe("desktop");
  });

  it("is the network's with neither", () => {
    expect(chooseClient().channel).toBe("network");
  });
});
