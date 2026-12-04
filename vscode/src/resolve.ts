import path from "node:path";

export type Resolution =
  | { kind: "binary"; binary: string; from: "setting" | "environment" }
  | { kind: "notFound"; reason: string };

const howToSet = "Set adanext.coordinatorPath in your user settings to the absolute path of adad.";

function absolute(value: string, platform: NodeJS.Platform): boolean {
  const p = platform === "win32" ? path.win32 : path.posix;
  // On Windows a drive path only: a UNC or device path would start a program from elsewhere.
  return p.isAbsolute(value) && (platform !== "win32" || /^[A-Za-z]:[\\/]/.test(value));
}

// The adad the extension may start when none is running: the user's own adanext.coordinatorPath
// (its global value, so no workspace or remote host can set it), else ADANEXT_ADAD. A value that
// is not an absolute path is "not found", never a reason to try the next one.
export function coordinatorBinary(setting: unknown, env: NodeJS.ProcessEnv, platform: NodeJS.Platform = process.platform): Resolution {
  if (typeof setting === "string" && setting !== "") {
    if (!absolute(setting, platform)) return { kind: "notFound", reason: `adanext.coordinatorPath must be an absolute path to adad. ${howToSet}` };
    return { kind: "binary", binary: setting, from: "setting" };
  }
  if (setting !== undefined && typeof setting !== "string") return { kind: "notFound", reason: `adanext.coordinatorPath is not a path. ${howToSet}` };
  const supplied = env.ADANEXT_ADAD;
  if (supplied) {
    if (!absolute(supplied, platform)) return { kind: "notFound", reason: `ADANEXT_ADAD must be an absolute path to adad. ${howToSet}` };
    return { kind: "binary", binary: supplied, from: "environment" };
  }
  return { kind: "notFound", reason: `adad is not running and no adad is configured. ${howToSet}` };
}
