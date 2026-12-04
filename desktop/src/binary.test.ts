import { describe, expect, it } from "vitest";
import { desktopBinary } from "./binary";

describe("the desktop's adad", () => {
  it("is ADANEXT_ADAD when set, else the one beside the desktop", () => {
    expect(desktopBinary({ ADANEXT_ADAD: "C:\\app\\adad.exe" }, "C:\\other", "win32")).toBe("C:\\app\\adad.exe");
    expect(desktopBinary({}, "C:\\app", "win32")).toBe("C:\\app\\adad.exe");
    expect(desktopBinary({}, "/app", "linux")).toBe("/app/adad");
  });

  it("refuses a relative ADANEXT_ADAD, which would be looked up on PATH or the working directory", () => {
    for (const [value, platform] of [["adad", "linux"], ["./adad", "linux"], ["adad.exe", "win32"], ["bin\\adad.exe", "win32"], ["\\adad.exe", "win32"], ["\\\\server\\share\\adad.exe", "win32"]] as const) {
      expect(() => desktopBinary({ ADANEXT_ADAD: value }, "/app", platform), value).toThrow("ADANEXT_ADAD must be an absolute path");
    }
  });
});
