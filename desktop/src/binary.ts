import path from "node:path";

// The adad the desktop starts: ADANEXT_ADAD when set, else the one beside the desktop's own
// executable. The fallback is the desktop's, which ships adad beside itself; the shared client
// takes only the binary it is given. A relative ADANEXT_ADAD is refused rather than looked up on
// PATH or the working directory.
export function desktopBinary(env: NodeJS.ProcessEnv, appDir: string, platform = process.platform): string {
  const p = platform === "win32" ? path.win32 : path.posix;
  const supplied = env.ADANEXT_ADAD;
  if (supplied) {
    if (!p.isAbsolute(supplied) || (platform === "win32" && !/^[A-Za-z]:[\\/]/.test(supplied))) throw new Error("ADANEXT_ADAD must be an absolute path to adad");
    return supplied;
  }
  return p.join(appDir, platform === "win32" ? "adad.exe" : "adad");
}
