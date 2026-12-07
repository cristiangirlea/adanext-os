import { execFile } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { existsSync } from "node:fs";
import { copyFile, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import { promisify } from "node:util";
import path from "node:path";
import { downloadAndUnzipVSCode, runTests } from "@vscode/test-electron";
import { call, coordinatorLocation, currentSID, endpoint, endpointPresent, probeCoordinator, waitForExit } from "../../../client-node/src/adad";

// Starts VS Code's extension test host once per scenario, against a real adad (fake engine) in a
// state directory of its own, and checks what each host leaves behind. No model calls.
const version = "1.146.0";
const root = path.resolve(__dirname, "..");
const bin = process.env.ADANEXT_E2E_BIN;
if (!bin) throw new Error("ADANEXT_E2E_BIN names the directory of the test builds of adad, fakeengine and editengine");
const exe = (name: string) => path.join(bin, process.platform === "win32" ? `${name}.exe` : name);

async function main(): Promise<void> {
  const work = await mkdtemp(path.join(os.tmpdir(), "ada-vscode-"));
  const state = path.join(work, "state");
  const name = `vscode-${randomUUID().slice(0, 8)}`;
  // The engine: editengine in front of the fake engine, so a task has changes for the diff view.
  const engine = path.join(work, path.basename(exe("editengine")));
  await copyFile(exe("editengine"), engine);
  await writeFile(engine + ".json", JSON.stringify({ Engine: exe("fakeengine") }));
  const hash = createHash("sha256").update(await readFile(engine)).digest("hex");
  const env = { ADANEXT_STATE_DIR: state, ADANEXT_NAME: name, ADANEXT_ENGINE: engine, ADANEXT_ENGINE_SHA256: hash, ADANEXT_ADAD: "" };
  const socket = endpoint(coordinatorLocation(env, os.homedir()), process.platform, process.platform === "win32" ? await currentSID() : undefined);
  // The workspace names the real adad: a repository must never choose what the extension starts.
  const workspace = path.join(work, "workspace");
  await mkdir(path.join(workspace, ".vscode"), { recursive: true });
  await writeFile(path.join(workspace, ".vscode", "settings.json"), JSON.stringify({ "adanext.coordinatorPath": exe("adad") }));
  // A repository, so the panel can import it, holding the files the diff view's task changes
  // (desktop/e2e/editengine), committed byte for byte.
  await mkdir(path.join(workspace, "src"), { recursive: true });
  await writeFile(path.join(workspace, "src", "edit.txt"), "one\n");
  await writeFile(path.join(workspace, "src", "old-name.txt"), "the first line\nthe second line\nthe third line\nthe fourth line\nthe fifth line\nthe sixth line\n");
  await writeFile(path.join(workspace, "src", "remove.txt"), "removed by the agent\n");
  const git = (...args: string[]) => promisify(execFile)("git", ["-c", "user.name=Ada test", "-c", "user.email=ada@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false", ...args], { cwd: workspace });
  await git("init", "-q", "-b", "main");
  await git("add", ".");
  await git("commit", "-q", "-m", "workspace");
  const vscodeExecutablePath = await downloadAndUnzipVSCode({ version, cachePath: path.join(root, ".vscode-test") });

  const host = async (scenario: string, user: Record<string, string>, expect: string, started = false, panel = false) => {
    const data = path.join(work, `user-${scenario}`);
    await mkdir(path.join(data, "User"), { recursive: true });
    await writeFile(path.join(data, "User", "settings.json"), JSON.stringify(user));
    console.log(`vscode host: ${scenario}`);
    await runTests({
      vscodeExecutablePath,
      extensionDevelopmentPath: root,
      extensionTestsPath: path.join(root, "dist-test", "suite.cjs"),
      launchArgs: [workspace, "--user-data-dir", data, "--extensions-dir", path.join(work, "extensions"), "--disable-extensions", "--disable-workspace-trust", "--skip-welcome", "--skip-release-notes", "--disable-gpu"],
      extensionTestsEnv: { ...env, ADA_EXPECT: expect, ADA_STARTED: started ? "1" : "0", ADA_PANEL: panel ? "1" : "0" },
    });
  };

  try {
    // The workspace's path alone: nothing starts.
    await host("workspace-only", {}, "notFound");
    if (await endpointPresent(socket)) throw new Error("adad started from the workspace's path");
    if (existsSync(state)) throw new Error("the state directory exists before any adad started");
    // The user's own setting: the extension starts adad, which outlives the host.
    await host("start", { "adanext.coordinatorPath": exe("adad") }, "connected", true);
    if (!(await probeCoordinator(socket, 2000))) throw new Error("adad stopped when the host exited");
    // No setting at all: the running adad is found, and nothing else is needed.
    await host("running", {}, "connected");
    if (!(await probeCoordinator(socket, 2000))) throw new Error("adad stopped when the second host exited");
    // "Ada: Open" against the running adad; its refused stop leaves adad running.
    // The owner's test project, which the panel's task goes in; seeded beside the running adad.
    await promisify(execFile)(exe("testseed"), ["seed", state]);
    await host("panel", {}, "connected", false, true);
    if (!(await probeCoordinator(socket, 2000))) throw new Error("adad stopped while the panel was open");
    console.log("vscode host: all scenarios passed");
  } finally {
    // The temporary folder goes even when stopping adad fails; a failed stop still fails the run.
    try {
      if (await endpointPresent(socket).catch(() => false)) {
        const counts = (await call(socket, { method: "GET", path: "/v1/coordinator/stop" })) as { others_running: number; others_queued: number };
        await call(socket, { method: "POST", path: "/v1/coordinator/stop", body: { others: counts.others_running + counts.others_queued }, idempotent: true });
        await waitForExit(socket);
      }
    } finally {
      await rm(work, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
    }
  }
}

main().then(() => process.exit(0), (error: unknown) => {
  console.error(error);
  process.exit(1);
});
