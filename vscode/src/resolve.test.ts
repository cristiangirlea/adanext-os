import { describe, expect, it } from "vitest";
import { coordinatorBinary } from "./resolve";

describe("the adad the extension may start", () => {
  it("is the user's adanext.coordinatorPath, ahead of ADANEXT_ADAD", () => {
    expect(coordinatorBinary("/opt/ada/adad", { ADANEXT_ADAD: "/other/adad" }, "linux")).toEqual({ kind: "binary", binary: "/opt/ada/adad", from: "setting" });
    expect(coordinatorBinary("C:\\Ada\\adad.exe", {}, "win32")).toEqual({ kind: "binary", binary: "C:\\Ada\\adad.exe", from: "setting" });
  });

  it("is ADANEXT_ADAD when the user set no path", () => {
    expect(coordinatorBinary(undefined, { ADANEXT_ADAD: "/opt/ada/adad" }, "linux")).toEqual({ kind: "binary", binary: "/opt/ada/adad", from: "environment" });
    expect(coordinatorBinary("", { ADANEXT_ADAD: "/opt/ada/adad" }, "linux")).toEqual({ kind: "binary", binary: "/opt/ada/adad", from: "environment" });
  });

  it("is not found for a path that is not absolute, never falling back to another", () => {
    for (const [setting, env, platform] of [
      ["adad", { ADANEXT_ADAD: "/opt/ada/adad" }, "linux"],
      ["./bin/adad", {}, "linux"],
      ["adad.exe", { ADANEXT_ADAD: "C:\\Ada\\adad.exe" }, "win32"],
      ["\\adad.exe", {}, "win32"],
      ["\\\\server\\share\\adad.exe", {}, "win32"],
    ] as const) {
      const found = coordinatorBinary(setting, env, platform);
      expect(found.kind, setting).toBe("notFound");
      expect(found.kind === "notFound" && found.reason, setting).toContain("adanext.coordinatorPath must be an absolute path");
    }
    for (const [env, platform] of [[{ ADANEXT_ADAD: "adad" }, "linux"], [{ ADANEXT_ADAD: "bin\\adad.exe" }, "win32"]] as const) {
      const found = coordinatorBinary(undefined, env, platform);
      expect(found.kind === "notFound" && found.reason).toContain("ADANEXT_ADAD must be an absolute path");
    }
  });

  it("is not found with neither, saying how to set it", () => {
    const found = coordinatorBinary(undefined, {}, "linux");
    expect(found.kind).toBe("notFound");
    expect(found.kind === "notFound" && found.reason).toContain("adanext.coordinatorPath");
    expect(coordinatorBinary(42, {}, "linux").kind).toBe("notFound");
  });
});
