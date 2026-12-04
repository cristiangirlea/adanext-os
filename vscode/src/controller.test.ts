import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import type { Status } from "./connect";
import { createController, statusTexts, userValue } from "./controller";

function deferred() {
  let resolve!: (status: Status) => void;
  const promise = new Promise<Status>((r) => { resolve = r; });
  return { promise, resolve };
}

function harness(outcomes: Status[]) {
  const shown: Status[] = [];
  const pending: ReturnType<typeof deferred>[] = [];
  let attempts = 0;
  const controller = createController((report) => {
    attempts++;
    const d = deferred();
    pending.push(d);
    const outcome = outcomes.shift() ?? { state: "notFound", reason: "unset" };
    return d.promise.then(() => { report(outcome); return outcome; });
  }, (s) => shown.push(s));
  const settle = async () => {
    for (let i = 0; i < 10; i++) {
      for (const d of pending.splice(0)) d.resolve({ state: "starting" });
      await new Promise((r) => setTimeout(r, 0));
    }
  };
  return { controller, shown, settle, attempts: () => attempts };
}

describe("the extension's connection state", () => {
  it("tries again when the user's setting changes and it is not connected", async () => {
    const h = harness([{ state: "notFound", reason: "unset" }, { state: "connected", socket: "s" }]);
    void h.controller.run();
    await h.settle();
    h.controller.settingChanged();
    await h.settle();
    expect(h.attempts()).toBe(2);
    expect(h.controller.status()).toEqual({ state: "connected", socket: "s" });
  });

  it("leaves a connection alone when the setting changes", async () => {
    const h = harness([{ state: "connected", socket: "s" }]);
    void h.controller.run();
    await h.settle();
    h.controller.settingChanged();
    await h.settle();
    expect(h.attempts()).toBe(1);
  });

  it("runs one more attempt after the current one when the setting changed during it", async () => {
    const h = harness([{ state: "failed", reason: "old path" }, { state: "connected", socket: "s" }]);
    void h.controller.run();
    h.controller.settingChanged();
    h.controller.settingChanged();
    expect(h.attempts()).toBe(1);
    await h.settle();
    expect(h.attempts()).toBe(2);
    expect(h.controller.status().state).toBe("connected");
  });

  it("shares one attempt between overlapping requests, and retries when asked again", async () => {
    const h = harness([{ state: "failed", reason: "x" }, { state: "notFound", reason: "y" }]);
    const a = h.controller.run();
    const b = h.controller.run();
    expect(a).toBe(b);
    await h.settle();
    void h.controller.run();
    await h.settle();
    expect(h.attempts()).toBe(2);
  });

  it("names each state in the status bar", () => {
    expect(statusTexts.starting.toLowerCase()).toContain("starting");
    expect(statusTexts.connected.toLowerCase()).toContain("connected");
    expect(statusTexts.notFound.toLowerCase()).toContain("not found");
    expect(statusTexts.failed.toLowerCase()).toContain("failed");
  });
});

describe("where the binary setting is read", () => {
  it("takes the user's value only, never a workspace's or a folder's", () => {
    expect(userValue({ globalValue: "/u/adad", workspaceValue: "/w/adad", workspaceFolderValue: "/f/adad" })).toBe("/u/adad");
    expect(userValue({ workspaceValue: "/w/adad", workspaceFolderValue: "/f/adad" })).toBeUndefined();
    expect(userValue(undefined)).toBeUndefined();
  });

  it("is declared application-scoped, so neither a workspace nor a remote host can set it", () => {
    const manifest = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));
    expect(manifest.contributes.configuration.properties["adanext.coordinatorPath"].scope).toBe("application");
    expect(manifest.extensionKind).toEqual(["ui"]);
    expect(manifest.capabilities.virtualWorkspaces).toBe(false);
  });
});
