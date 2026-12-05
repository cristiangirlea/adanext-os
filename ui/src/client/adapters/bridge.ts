import { AdaError, type AdaClient, type BridgeApi, type BridgeResult } from "../api";

// The desktop adapter: the preload bridge exposes window.ada (BridgeApi) and Electron's main
// process forwards each call to adad over the pipe or socket. This is the only module that may
// name window.ada (ui/src/boundary.test.ts enforces it).

declare global {
  interface Window {
    ada?: BridgeApi;
  }
}

function bridge(): BridgeApi {
  const api = window.ada;
  if (!api) throw new AdaError("bridge_unavailable", 0, "this page is not running in the Ada desktop shell");
  return api;
}

// main.tsx's choice of shell: whether the desktop's preload bridge is present.
export function hasBridge(): boolean {
  return typeof window !== "undefined" && window.ada !== undefined;
}

// The network channel's own routes: the desktop and the editor are local and never sign in.
function networkOnly(): Promise<never> {
  return Promise.reject(new AdaError("network_only", 0, "signing in and the account page are for the browser; this shell is a local channel"));
}

function unwrap<T>(result: BridgeResult<T>): T {
  if (result.ok) return result.value;
  throw new AdaError(result.error.code, result.error.status, result.error.message, result.error.request_id, result.error.details);
}

export function createBridgeClient(): AdaClient {
  return createShellClient(bridge, "desktop");
}

// A local shell's client over its BridgeApi: the desktop's preload bridge, or the editor's
// webview (./webview). Each shell's allowlist decides which of these calls reach adad.
export function createShellClient(bridge: () => BridgeApi, channel: "desktop" | "editor"): AdaClient {
  return {
    createTask: async (input) => unwrap(await bridge().createTask(input)),
    listTasks: async () => unwrap(await bridge().listTasks()),
    getTask: async (id) => unwrap(await bridge().getTask(id)),
    ready: async (id, revision) => unwrap(await bridge().ready(id, revision)),
    start: async (id, revision, policy) => unwrap(await bridge().start(id, revision, policy)),
    cancel: async (id, revision) => unwrap(await bridge().cancel(id, revision)),
    subscribeEvents: (attemptId, onMessage) => bridge().subscribeEvents(attemptId, onMessage),
    stopCounts: async () => unwrap(await bridge().stopCounts()),
    stop: async (others) => unwrap(await bridge().stop(others)),
    finishQuit: async () => { unwrap(await bridge().finishQuit()); },
    onQuitRequested: (listener) => bridge().onQuitRequested(listener),
    experience: async () => unwrap(await bridge().experience()),
    capabilities: async () => unwrap(await bridge().capabilities()),
    importRoots: async () => unwrap(await bridge().importRoots()),
    browseRoot: async (id, path) => unwrap(await bridge().browseRoot(id, path)),
    inspectInRoot: async (id, path) => unwrap(await bridge().inspectInRoot(id, path)),
    importFromRoot: async (id, path, name) => unwrap(await bridge().importFromRoot(id, path, name)),
    projectUntracked: async (projectId) => unwrap(await bridge().projectUntracked(projectId)),
    allImportRoots: async () => unwrap(await bridge().allImportRoots()),
    addImportRoot: async (label) => unwrap(await bridge().addImportRoot(label)),
    removeImportRoot: async (id) => { unwrap(await bridge().removeImportRoot(id)); },
    grantImportRoot: async (id, user) => { unwrap(await bridge().grantImportRoot(id, user)); },
    revokeImportRoot: async (id, user) => { unwrap(await bridge().revokeImportRoot(id, user)); },
    chooseFolder: async () => unwrap(await bridge().chooseFolder()),
    inspectFolder: async (handle) => unwrap(await bridge().inspectFolder(handle)),
    importFolder: async (handle, name) => unwrap(await bridge().importFolder(handle, name)),
    snapshot: async (handle, selection) => unwrap(await bridge().snapshot(handle, selection)),
    // A local shell's snapshot is of the folder chosen in its own dialog, through snapshot.
    snapshotProject: () => Promise.reject(new AdaError("network_only", 0, "this shell takes a snapshot of the folder chosen in its import dialog")),
    changes: async (taskId) => unwrap(await bridge().changes(taskId)),
    files: async (taskId, path) => unwrap(await bridge().files(taskId, path)),
    checks: async (taskId) => unwrap(await bridge().checks(taskId)),
    checkLog: async (taskId, checkId) => unwrap(await bridge().checkLog(taskId, checkId)),
    findings: async (taskId) => unwrap(await bridge().findings(taskId)),
    addFinding: async (taskId, body) => unwrap(await bridge().addFinding(taskId, body)),
    accept: async (taskId, revision, commit, generation, secrets) => unwrap(await bridge().accept(taskId, revision, commit, generation, secrets)),
    refine: async (taskId, revision, request) => unwrap(await bridge().refine(taskId, revision, request)),
    decide: async (attemptId, decision) => unwrap(await bridge().decide(attemptId, decision)),
    members: async (projectId) => unwrap(await bridge().members(projectId)),
    setMember: async (projectId, user, role) => unwrap(await bridge().setMember(projectId, user, role)),
    removeMember: async (projectId, user) => unwrap(await bridge().removeMember(projectId, user)),
    setDefaultMode: async (projectId, mode) => unwrap(await bridge().setDefaultMode(projectId, mode)),
    listAccounts: async () => unwrap(await bridge().listAccounts()),
    createAccount: async (input) => unwrap(await bridge().createAccount(input)),
    updateAccount: async (id, change) => unwrap(await bridge().updateAccount(id, change)),
    removeAccount: async (id) => { unwrap(await bridge().removeAccount(id)); },
    issueEnrollmentCode: async (id) => unwrap(await bridge().issueEnrollmentCode(id)),
    recoverAccount: async (id) => unwrap(await bridge().recoverAccount(id)),
    listSessions: async () => unwrap(await bridge().listSessions()),
    revokeSession: async (id) => { unwrap(await bridge().revokeSession(id)); },
    listener: async () => unwrap(await bridge().listener()),
    setListener: async (setting) => unwrap(await bridge().setListener(setting)),
    installListenerCertificate: async () => unwrap(await bridge().installListenerCertificate()),
    installDnsToken: async (zoneId) => unwrap(await bridge().installDnsToken(zoneId)),
    removeDnsToken: async () => unwrap(await bridge().removeDnsToken()),
    channel,
    projects: async () => unwrap(await bridge().listProjects()),
    account: networkOnly,
    pollAccount: networkOnly,
    ownSessions: networkOnly,
    revokeOwnSession: networkOnly,
    ownCredentials: networkOnly,
    removeOwnCredential: networkOnly,
    logout: networkOnly,
    // A local channel has no session to lose.
    onSessionEnded: () => () => {},
    passkeyLogin: networkOnly,
    passwordLogin: networkOnly,
    enrollmentOptions: networkOnly,
    enrollPasskey: networkOnly,
    enrollPassword: networkOnly,
  };
}
