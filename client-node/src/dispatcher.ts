import { randomUUID } from "node:crypto";
import path from "node:path";
import type { BridgeResult, CheckDefinition, ExecutionPolicy, NewTask, StreamMessage } from "../../ui/src/client/api";
import { BadResponse, call, callText, isUnreachable, listingLimit, Refusal } from "./adad";
import { openEventStream, type EventStream, type StreamOptions } from "./sse";

// The dispatcher between a shell's page and adad. A shell (the desktop's bridge, the editor's
// extension) checks where a call came from and hands it here with the caller's identity; the
// dispatcher refuses a method off the shell's allowlist, checks the arguments' shape, and forwards
// the call as the matching /v1 request, adad's refusal coming back as adad's code. It decides no
// permission of its own: that stays adad's (decisions log, 2026-10-14, #5; 2026-12-04, M4c).

// One page of one shell: the state a call leaves (chosen folders, event streams) is kept to the
// caller with the same id.
export interface Caller {
  id: string;
  // Delivers an event of the caller's subscription subId.
  push(subId: string, message: StreamMessage): void;
  // False once the page is gone; a stream then stops pushing.
  alive(): boolean;
}

// Every method the dispatcher knows, which the desktop offers in full.
export const desktopMethods: ReadonlySet<string> = new Set([
  "experience", "capabilities", "listProjects", "createTask", "listTasks", "getTask", "ready", "start", "cancel",
  "subscribe", "unsubscribe", "chooseFolder", "inspectFolder", "importFolder", "snapshot", "projectUntracked",
  "changes", "files", "checks", "checkLog", "findings", "addFinding", "accept", "refine", "decide",
  "listAccounts", "createAccount", "updateAccount", "removeAccount", "issueEnrollmentCode", "recoverAccount",
  "listSessions", "revokeSession", "listener", "setListener", "installListenerCertificate", "installDnsToken",
  "removeDnsToken", "importRoots", "browseRoot", "inspectInRoot", "importFromRoot", "allImportRoots",
  "addImportRoot", "removeImportRoot", "grantImportRoot", "revokeImportRoot", "members", "setMember",
  "removeMember", "setDefaultMode", "stopCounts", "stop", "finishQuit",
]);

// The editor's methods (docs/backlog.md, M4c): the workspace, starts and decisions, and the
// accounts list, which the UI reads only for the owner's id a decision's Allow needs. Stopping
// adad and the owner's settings stay in the desktop.
export const editorMethods: ReadonlySet<string> = new Set([
  "experience", "capabilities", "listProjects", "createTask", "listTasks", "getTask", "ready", "start", "cancel",
  "subscribe", "unsubscribe", "chooseFolder", "inspectFolder", "importFolder", "snapshot", "projectUntracked",
  "changes", "files", "checks", "checkLog", "findings", "addFinding", "accept", "refine", "decide", "listAccounts",
]);

export interface DispatcherOptions<C extends Caller> {
  // The pipe or socket adad listens on; undefined when the shell was not told one.
  socketPath: string | undefined;
  // The methods this shell offers; any other is refused before its arguments are read.
  allow: ReadonlySet<string>;
  openStream?: (options: StreamOptions) => EventStream;
  finishQuit?: () => Promise<void>;
  // The shell's folder chooser for the calling page: the chosen path, or null. A path enters only
  // this way (decisions log, 2026-10-20).
  chooseFolder?: (caller: C, title: string) => Promise<string | null>;
  // The desktop's file dialogs for the listener's certificate and key: their paths, or null when
  // the owner cancelled one. The paths go to adad and never to the page.
  chooseCertificate?: (caller: C) => Promise<{ certificate: string; key: string } | null>;
  // The desktop's file dialog for the DNS token: its path, or null when cancelled. Like the
  // certificate's, the path goes to adad and never to the page.
  chooseDnsToken?: (caller: C) => Promise<string | null>;
  now?: () => number;
}

export interface Dispatcher<C extends Caller> {
  handle(caller: C, method: unknown, args: unknown): Promise<BridgeResult<unknown>>;
  // Closes the streams of the caller with this id.
  drop(callerId: string): void;
  close(): void;
}

const idPattern = /^[A-Za-z0-9_-]{1,128}$/;
const commitPattern = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/;
const modes = new Set<ExecutionPolicy["mode"]>(["readonly", "auto", "yolo"]);
const roles = new Set(["owner", "member"]);
const decisions = new Set(["allow", "deny"]);
// A chosen folder's handle lives this long, for the inspect, import, snapshot and create calls.
const folderTtlMs = 15 * 60 * 1000;
// The most of a check log the renderer is sent; the whole log stays an artifact in adad.
export const checkLogLimit = 1 << 20;
const changesLimit = 32 << 20;
const filesLimit = 4 << 20;
const maxFinding = 16 << 10;
const maxCommitPath = 4096;
const maxSelected = 1000;
const maxSecretAcks = 1000;
const maxSecretReason = 1 << 10;
// adad takes an account name of 1 to 64 printable characters.
const maxAccountName = 64;
// adad checks the listener's address and name; a host name is at most 253 bytes.
const maxListenerField = 255;
// The DNS zone's id, as the owner copies it from the zone's overview.
const zonePattern = /^[0-9A-Fa-f]{32}$/;

function refused(code: string, message: string): BridgeResult<never> {
  return { ok: false, error: { code, status: 0, message } };
}

function isId(value: unknown): value is string {
  return typeof value === "string" && idPattern.test(value);
}
function isRevision(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}
function isCount(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}
function isRecord(value: unknown): value is Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) return false;
  const proto: unknown = Object.getPrototypeOf(value);
  return proto === Object.prototype || proto === null;
}
function hasKeys(value: Record<string, unknown>, required: string[], optional: string[] = []): boolean {
  const keys = Object.keys(value);
  return required.every((k) => keys.includes(k)) && keys.every((k) => required.includes(k) || optional.includes(k));
}
function isStrings(value: unknown, max: number): value is string[] {
  return Array.isArray(value) && value.length <= max && value.every((v) => typeof v === "string");
}
// The shape of a declared check; adad checks its limits (M4.2).
function isCheck(value: unknown): value is CheckDefinition {
  return (
    isRecord(value) &&
    hasKeys(value, ["argv"], ["name", "workdir", "timeout", "max_output_bytes", "env"]) &&
    isStrings(value.argv, 256) &&
    value.argv.length > 0 &&
    (value.name === undefined || typeof value.name === "string") &&
    (value.workdir === undefined || typeof value.workdir === "string") &&
    (value.timeout === undefined || typeof value.timeout === "string") &&
    (value.max_output_bytes === undefined || (typeof value.max_output_bytes === "number" && Number.isSafeInteger(value.max_output_bytes))) &&
    (value.env === undefined || isStrings(value.env, 64))
  );
}
function isNewTask(value: unknown): value is NewTask {
  return (
    isRecord(value) &&
    hasKeys(value, ["project", "objective"], ["criteria", "snapshot", "checks"]) &&
    typeof value.project === "string" &&
    value.project !== "" &&
    typeof value.objective === "string" &&
    value.objective !== "" &&
    (value.criteria === undefined || typeof value.criteria === "string") &&
    (value.snapshot === undefined || isId(value.snapshot)) &&
    (value.checks === undefined || (Array.isArray(value.checks) && value.checks.length <= 16 && value.checks.every(isCheck)))
  );
}
function isSelection(value: unknown): value is { untracked: string[]; include_sensitive: string[]; include_changes?: boolean } {
  return (
    isRecord(value) &&
    hasKeys(value, ["untracked", "include_sensitive"], ["include_changes"]) &&
    isStrings(value.untracked, maxSelected) &&
    isStrings(value.include_sensitive, maxSelected) &&
    (value.include_changes === undefined || typeof value.include_changes === "boolean")
  );
}
function isRefine(value: unknown): boolean {
  if (!isRecord(value) || typeof value.acknowledge_provider_changes !== "boolean") return false;
  const policy: Record<string, unknown> = { ...value };
  delete policy.acknowledge_provider_changes;
  return isPolicy(policy);
}
// The answers to a scan's open findings at accept; adad checks they match its findings.
function isSecretAcks(value: unknown): boolean {
  return (
    Array.isArray(value) &&
    value.length <= maxSecretAcks &&
    value.every(
      (a) =>
        isRecord(a) &&
        hasKeys(a, ["finding", "kind"], ["reason"]) &&
        typeof a.finding === "string" &&
        /^[A-Za-z0-9_-]{1,64}$/.test(a.finding) &&
        (a.kind === "test" || a.kind === "real") &&
        (a.reason === undefined || (typeof a.reason === "string" && a.reason.length <= maxSecretReason && !a.reason.includes("\u0000"))),
    )
  );
}
// adad checks a name's characters and uniqueness; the bridge only its shape.
function isNewAccount(value: unknown): boolean {
  return (
    isRecord(value) &&
    hasKeys(value, ["name", "password_allowed"]) &&
    typeof value.name === "string" &&
    value.name !== "" &&
    [...value.name].length <= maxAccountName &&
    typeof value.password_allowed === "boolean"
  );
}
function isAccountChange(value: unknown): boolean {
  return (
    isRecord(value) &&
    Object.keys(value).length > 0 &&
    hasKeys(value, [], ["disabled", "password_allowed"]) &&
    (value.disabled === undefined || typeof value.disabled === "boolean") &&
    (value.password_allowed === undefined || typeof value.password_allowed === "boolean")
  );
}
function isListenerSetting(value: unknown): boolean {
  return (
    isRecord(value) &&
    hasKeys(value, ["enabled", "address", "name"]) &&
    typeof value.enabled === "boolean" &&
    typeof value.address === "string" &&
    value.address.length <= maxListenerField &&
    typeof value.name === "string" &&
    value.name.length <= maxListenerField
  );
}
function isChooserPath(value: unknown): value is string {
  return isCommitPath(value) && (value === "" ||
    (!/[:\\\0]/.test(value) && value.split("/").every(part => part !== "" && part !== "." && part !== "..")));
}

// A path inside a commit, as the files route takes it: never a host path, which it cannot reach.
function isCommitPath(value: unknown): value is string {
  // encodeURIComponent throws on lone surrogates. Unicode mode leaves valid pairs intact.
  return typeof value === "string" && value.length <= maxCommitPath && !/[\0\uD800-\uDFFF]/u.test(value);
}
// A folder from the dialog: an absolute local path. A UNC or device path is refused, as adad
// refuses it.
function isLocalFolder(value: unknown): value is string {
  if (typeof value !== "string" || value === "" || value.includes("\u0000")) return false;
  if (process.platform === "win32") return /^[A-Za-z]:[\\/]/.test(value);
  return path.posix.isAbsolute(value);
}
// carriesPath finds a `path` field in a call's arguments: the renderer never sends one.
function carriesPath(args: unknown[]): boolean {
  return args.some((arg) => arg !== null && typeof arg === "object" && !Array.isArray(arg) && Object.prototype.hasOwnProperty.call(arg, "path"));
}
function isPolicy(value: unknown): value is ExecutionPolicy {
  return (
    isRecord(value) &&
    hasKeys(value, ["backend", "model", "effort", "mode"], ["timeout", "max_turns"]) &&
    typeof value.backend === "string" &&
    typeof value.model === "string" &&
    typeof value.effort === "string" &&
    typeof value.mode === "string" &&
    modes.has(value.mode as ExecutionPolicy["mode"]) &&
    // adad checks the caps' ranges; the bridge only their shape.
    (value.timeout === undefined || (typeof value.timeout === "string" && /^[0-9a-z.]{1,32}$/.test(value.timeout))) &&
    (value.max_turns === undefined || (typeof value.max_turns === "number" && Number.isSafeInteger(value.max_turns) && value.max_turns > 0))
  );
}

interface Folder {
  path: string;
  callerId: string;
  expires: number;
  project?: string;
  snapshot?: string;
}

export function createDispatcher<C extends Caller>(options: DispatcherOptions<C>): Dispatcher<C> {
  const now = options.now ?? Date.now;
  const folders = new Map<string, Folder>();
  const openStream = options.openStream ?? openEventStream;
  const streams = new Map<string, { stream: EventStream; callerId: string }>();
  let closed = false;
  // Each caller's stop, in flight or accepted. Kept across drop(): a reload must not lose it.
  const stops = new Map<string, { accepted: boolean; request?: Promise<BridgeResult<unknown>> }>();

  const key = (callerId: string, subId: string): string => `${callerId}:${subId}`;

  // A caller's streams close when its shell drops it: the desktop drops a window when its
  // document is replaced, its renderer is gone or it is destroyed.
  const drop = (callerId: string): void => {
    for (const [k, entry] of streams) {
      if (entry.callerId === callerId) {
        entry.stream.close();
        streams.delete(k);
      }
    }
  };

  // send runs one request to adad and maps every failure the same way: adad's refusal with its
  // request id and details, an unreadable answer, an unreachable coordinator.
  const send = async (request: (socketPath: string) => Promise<unknown>): Promise<BridgeResult<unknown>> => {
    if (options.socketPath === undefined) return refused("coordinator_unreachable", "the shell was not told adad's pipe or socket");
    try {
      return { ok: true, value: await request(options.socketPath) };
    } catch (error) {
      if (error instanceof Refusal) {
        const refusal: BridgeResult<never> = { ok: false, error: { code: error.code, status: error.status, message: error.message } };
        if (error.requestId !== undefined) refusal.error.request_id = error.requestId;
        if (error.details !== undefined) refusal.error.details = error.details;
        return refusal;
      }
      if (error instanceof BadResponse) return refused(error.code, error.message);
      if (isUnreachable(error)) return refused("coordinator_unreachable", `adad is not reachable at ${options.socketPath}`);
      return refused("internal", error instanceof Error ? error.message : String(error));
    }
  };
  const forward = (request: Parameters<typeof call>[1]): Promise<BridgeResult<unknown>> => send((socketPath) => call(socketPath, request));
  const forwardText = (urlPath: string): Promise<BridgeResult<unknown>> => send((socketPath) => callText(socketPath, urlPath, checkLogLimit));

  // The folder a handle stands for, to the window that chose it, while the handle lives.
  const folder = (caller: C, handle: string): Folder | undefined => {
    const entry = folders.get(handle);
    if (!entry) return undefined;
    if (entry.expires <= now()) {
      folders.delete(handle);
      return undefined;
    }
    return entry.callerId === caller.id ? entry : undefined;
  };
  const expired = (): BridgeResult<never> => refused("folder_expired", "choose the folder again: this choice has expired or belongs to another window");

  const chooseFolder = async (caller: C): Promise<BridgeResult<unknown>> => {
    if (!options.chooseFolder) return refused("malformed_call", "this shell has no folder dialog");
    const chosen = await options.chooseFolder(caller, "Import a repository");
    if (chosen === null) return { ok: true, value: null };
    if (!isLocalFolder(chosen)) return refused("malformed_call", "the folder must be a local absolute path");
    for (const [h, entry] of folders) if (entry.expires <= now()) folders.delete(h);
    const handle = randomUUID();
    folders.set(handle, { path: chosen, callerId: caller.id, expires: now() + folderTtlMs });
    return { ok: true, value: { handle, path: chosen } };
  };

  const installCertificate = async (caller: C): Promise<BridgeResult<unknown>> => {
    if (!options.chooseCertificate) return refused("malformed_call", "this shell has no certificate dialog");
    const chosen: unknown = await options.chooseCertificate(caller);
    if (chosen === null) return { ok: true, value: null };
    // A file is checked as a folder is: a local absolute path.
    if (!isRecord(chosen) || !hasKeys(chosen, ["certificate", "key"]) || !isLocalFolder(chosen.certificate) || !isLocalFolder(chosen.key)) {
      return refused("malformed_call", "the certificate and key must be local absolute paths");
    }
    return forward({ method: "PUT", path: "/v1/listener/certificate", body: { certificate: chosen.certificate, key: chosen.key } });
  };

  const installDnsToken = async (caller: C, zoneId: string): Promise<BridgeResult<unknown>> => {
    if (!options.chooseDnsToken) return refused("malformed_call", "this shell has no token dialog");
    const chosen: unknown = await options.chooseDnsToken(caller);
    if (chosen === null) return { ok: true, value: null };
    if (!isLocalFolder(chosen)) return refused("malformed_call", "the token file must be a local absolute path");
    return forward({ method: "PUT", path: "/v1/listener/dns-token", body: { path: chosen, zone_id: zoneId } });
  };

  const subscribe = (caller: C, subId: string, attemptId: string): BridgeResult<null> => {
    const k = key(caller.id, subId);
    if (streams.has(k)) return refused("malformed_call", `subscription ${subId} is already open`);
    if (options.socketPath === undefined) return refused("coordinator_unreachable", "the shell was not told adad's pipe or socket");
    const push = (message: StreamMessage): void => {
      if (closed || !streams.has(k) || !caller.alive()) return;
      caller.push(subId, message);
    };
    const stream = openStream({ socketPath: options.socketPath, attemptId, onMessage: push });
    streams.set(k, { stream, callerId: caller.id });
    return { ok: true, value: null };
  };

  const unsubscribe = (caller: C, subId: string): BridgeResult<null> => {
    const k = key(caller.id, subId);
    const entry = streams.get(k);
    if (!entry) return refused("malformed_call", `no subscription ${subId} for this sender`);
    entry.stream.close();
    streams.delete(k);
    return { ok: true, value: null };
  };

  return {
    async handle(caller, method, args) {
      if (closed) return refused("internal", "the bridge is closed");
      if (typeof method !== "string" || !Array.isArray(args)) return refused("malformed_call", "a method name and an argument list are required");
      if (!desktopMethods.has(method)) return refused("malformed_call", `unknown method ${method}`);
      // Before any argument is read: a shell is offered only its own methods.
      if (!options.allow.has(method)) return refused("method_refused", `${method} is not offered here`);
      const bad = (): BridgeResult<never> => refused("malformed_call", `malformed arguments for ${method}`);
      if (carriesPath(args)) return refused("path_refused", "a folder enters only through the desktop's folder dialog");
      switch (method) {
        case "createTask": {
          if (args.length !== 1 || !isNewTask(args[0])) return bad();
          const input = args[0];
          const result = await forward({ method: "POST", path: "/v1/tasks", body: input, idempotent: true });
          // A folder's handle has done its work once a task holds its snapshot.
          if (result.ok && input.snapshot !== undefined) {
            for (const [h, entry] of folders) if (entry.snapshot === input.snapshot && entry.callerId === caller.id) folders.delete(h);
          }
          return result;
        }
        case "importRoots":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/import-roots", limit: listingLimit });
        case "browseRoot": {
          if (args.length !== 2 || !isId(args[0]) || !isChooserPath(args[1])) return bad();
          const path = `/v1/import-roots/${args[0]}/browse?path=${encodeURIComponent(args[1])}`;
          return send(async (socket) => {
            let truncated = false;
            const directories = await call(socket, { method: "GET", path, limit: listingLimit, onHeaders: (h) => { truncated = h["x-ada-truncated"] === "true"; } });
            return { directories, truncated };
          });
        }
        case "inspectInRoot":
          if (args.length !== 2 || !isId(args[0]) || !isChooserPath(args[1])) return bad();
          return forward({ method: "POST", path: `/v1/import-roots/${args[0]}/inspect`, body: { path: args[1] }, limit: changesLimit });
        case "importFromRoot":
          if ((args.length !== 2 && args.length !== 3) || !isId(args[0]) || !isChooserPath(args[1]) || (args.length === 3 && (typeof args[2] !== "string" || args[2].length > 200))) return bad();
          return forward({ method: "POST", path: `/v1/import-roots/${args[0]}/import`, body: { path: args[1], name: args[2] }, idempotent: true });
        case "projectUntracked":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "GET", path: `/v1/projects/${args[0]}/untracked`, limit: changesLimit });
        case "allImportRoots":
          if (args.length !== 0) return bad();
          return send(async (socket) => {
            const roots = await call(socket, { method: "GET", path: "/v1/import-roots/all", limit: listingLimit }) as { id: string; label: string; grants: string[] }[];
            return roots.map(({ id, label, grants }) => ({ id, label, grants }));
          });
        case "addImportRoot": {
          if (!options.chooseFolder || args.length > 1 || (args.length === 1 && (typeof args[0] !== "string" || args[0].length > 200))) return bad();
          const chosen = await options.chooseFolder(caller, "Add an import root");
          if (chosen === null) return { ok: true, value: null };
          if (!isLocalFolder(chosen)) return bad();
          return forward({ method: "POST", path: "/v1/import-roots", body: { path: chosen, label: args[0] }, idempotent: true });
        }
        case "removeImportRoot":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "DELETE", path: `/v1/import-roots/${args[0]}`, idempotent: true });
        case "grantImportRoot":
        case "revokeImportRoot":
          if (args.length !== 2 || !isId(args[0]) || !isId(args[1])) return bad();
          return forward({ method: method === "grantImportRoot" ? "PUT" : "DELETE", path: `/v1/import-roots/${args[0]}/grants/${args[1]}`, idempotent: true });
        case "chooseFolder":
          if (args.length !== 0) return bad();
          return chooseFolder(caller);
        case "inspectFolder": {
          if (args.length !== 1 || !isId(args[0])) return bad();
          const entry = folder(caller, args[0]);
          if (!entry) return expired();
          return forward({ method: "POST", path: "/v1/projects/inspect", body: { path: entry.path }, limit: changesLimit });
        }
        case "importFolder": {
          if (args.length !== 2 || !isId(args[0]) || typeof args[1] !== "string" || args[1].length > 200) return bad();
          const entry = folder(caller, args[0]);
          if (!entry) return expired();
          const result = await forward({ method: "POST", path: "/v1/projects", body: { path: entry.path, name: args[1] }, idempotent: true });
          const project = result.ok ? (result.value as { id?: unknown } | null)?.id : result.error.code === "already_imported" ? result.error.details?.project : undefined;
          if (isId(project)) entry.project = project;
          return result;
        }
        case "snapshot": {
          if (args.length !== 2 || !isId(args[0]) || !isSelection(args[1])) return bad();
          const entry = folder(caller, args[0]);
          if (!entry) return expired();
          if (entry.project === undefined) return refused("malformed_call", "import the folder before taking its snapshot");
          const result = await forward({ method: "POST", path: `/v1/projects/${entry.project}/snapshots`, body: args[1], idempotent: true });
          const id = result.ok ? (result.value as { id?: unknown } | null)?.id : undefined;
          if (isId(id)) entry.snapshot = id;
          return result;
        }
        case "experience":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/experience" });
        case "capabilities":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/capabilities" });
        case "changes":
        case "checks":
        case "findings":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "GET", path: `/v1/tasks/${args[0]}/${method}`, limit: changesLimit });
        case "files":
          // A third argument, "base", reads the path at the imported-changes commit the changes diff from.
          if (args.length < 2 || args.length > 3 || !isId(args[0]) || !isCommitPath(args[1]) || (args.length === 3 && args[2] !== "base")) return bad();
          return forward({ method: "GET", path: `/v1/tasks/${args[0]}/files?path=${encodeURIComponent(args[1])}${args.length === 3 ? "&at=base" : ""}`, limit: filesLimit });
        case "checkLog":
          if (args.length !== 2 || !isId(args[0]) || !isId(args[1])) return bad();
          return forwardText(`/v1/tasks/${args[0]}/checks/${args[1]}/log`);
        case "addFinding":
          if (args.length !== 2 || !isId(args[0]) || typeof args[1] !== "string" || args[1].trim() === "" || args[1].length > maxFinding) return bad();
          return forward({ method: "POST", path: `/v1/tasks/${args[0]}/findings`, body: { body: args[1] }, idempotent: true });
        case "accept":
          if (args.length !== 5 || !isId(args[0]) || !isRevision(args[1]) || typeof args[2] !== "string" || !commitPattern.test(args[2]) || !isRevision(args[3]) || !isSecretAcks(args[4])) return bad();
          return forward({ method: "POST", path: `/v1/tasks/${args[0]}/accept`, revision: args[1], body: { commit: args[2], generation: args[3], secrets: args[4] }, idempotent: true });
        case "refine":
          if (args.length !== 3 || !isId(args[0]) || !isRevision(args[1]) || !isRefine(args[2])) return bad();
          return forward({ method: "POST", path: `/v1/tasks/${args[0]}/refine`, revision: args[1], body: args[2], idempotent: true });
        case "listAccounts":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/accounts" });
        case "createAccount":
          if (args.length !== 1 || !isNewAccount(args[0])) return bad();
          return forward({ method: "POST", path: "/v1/accounts", body: args[0], idempotent: true });
        case "updateAccount":
          if (args.length !== 2 || !isId(args[0]) || !isAccountChange(args[1])) return bad();
          return forward({ method: "PATCH", path: `/v1/accounts/${args[0]}`, body: args[1], idempotent: true });
        case "removeAccount":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "DELETE", path: `/v1/accounts/${args[0]}`, idempotent: true, emptyOk: true });
        case "issueEnrollmentCode":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "POST", path: `/v1/accounts/${args[0]}/enrollment-codes`, idempotent: true });
        case "recoverAccount":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "POST", path: `/v1/accounts/${args[0]}/recover`, idempotent: true });
        case "listSessions":
          if (args.length !== 0) return bad();
          // Not paginated: every live session of every account.
          return forward({ method: "GET", path: "/v1/sessions", limit: listingLimit });
        case "revokeSession":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "DELETE", path: `/v1/sessions/${args[0]}`, idempotent: true, emptyOk: true });
        case "listener":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/listener" });
        case "setListener":
          if (args.length !== 1 || !isListenerSetting(args[0])) return bad();
          return forward({ method: "PUT", path: "/v1/listener", body: args[0] });
        case "installListenerCertificate":
          if (args.length !== 0) return bad();
          return installCertificate(caller);
        case "installDnsToken":
          // The zone is checked before the dialog opens, so a typo never costs a pick.
          if (args.length !== 1 || typeof args[0] !== "string" || !zonePattern.test(args[0])) return bad();
          return installDnsToken(caller, args[0]);
        case "removeDnsToken":
          if (args.length !== 0) return bad();
          return forward({ method: "DELETE", path: "/v1/listener/dns-token" });
        case "listProjects":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/projects", limit: listingLimit });
        case "listTasks":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/tasks", limit: listingLimit });
        case "getTask":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "GET", path: `/v1/tasks/${args[0]}` });
        case "ready":
        case "cancel":
          if (args.length !== 2 || !isId(args[0]) || !isRevision(args[1])) return bad();
          return forward({ method: "POST", path: `/v1/tasks/${args[0]}/${method}`, revision: args[1], idempotent: true });
        case "start":
          if (args.length !== 3 || !isId(args[0]) || !isRevision(args[1]) || !isPolicy(args[2])) return bad();
          return forward({ method: "POST", path: `/v1/tasks/${args[0]}/start`, revision: args[1], body: args[2], idempotent: true });
        case "stopCounts":
          if (args.length !== 0) return bad();
          return forward({ method: "GET", path: "/v1/coordinator/stop" });
        case "stop": {
          if (args.length !== 1 || !isCount(args[0])) return bad();
          const others = args[0];
          // Repeated clicks share the stop in flight or accepted; a refusal, a changed count
          // among them, permits the owner's next confirmation.
          let latch = stops.get(caller.id);
          if (!latch) stops.set(caller.id, (latch = { accepted: false }));
          const own = latch;
          own.request ??= (async () => {
            const result = await forward({ method: "POST", path: "/v1/coordinator/stop", body: { others }, idempotent: true });
            if (result.ok) own.accepted = true;
            else own.request = undefined;
            return result;
          })();
          return own.request;
        }
        case "decide":
          if (args.length !== 2 || !isId(args[0]) || typeof args[1] !== "string" || !decisions.has(args[1])) return bad();
          return forward({ method: "POST", path: `/v1/attempts/${args[0]}/decision`, body: { decision: args[1] }, idempotent: true });
        case "members":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return forward({ method: "GET", path: `/v1/projects/${args[0]}/members`, limit: listingLimit });
        case "setMember":
          if (args.length !== 3 || !isId(args[0]) || !isId(args[1]) || typeof args[2] !== "string" || !roles.has(args[2])) return bad();
          return forward({ method: "PUT", path: `/v1/projects/${args[0]}/members/${args[1]}`, body: { role: args[2] }, idempotent: true, limit: listingLimit });
        case "removeMember":
          if (args.length !== 2 || !isId(args[0]) || !isId(args[1])) return bad();
          return forward({ method: "DELETE", path: `/v1/projects/${args[0]}/members/${args[1]}`, idempotent: true, limit: listingLimit });
        case "setDefaultMode":
          if (args.length !== 2 || !isId(args[0]) || typeof args[1] !== "string" || !modes.has(args[1] as ExecutionPolicy["mode"])) return bad();
          return forward({ method: "PUT", path: `/v1/projects/${args[0]}/default-mode`, body: { mode: args[1] }, idempotent: true });
        case "finishQuit":
          if (args.length !== 0 || !stops.get(caller.id)?.accepted || !options.finishQuit) return bad();
          try {
            await options.finishQuit();
            return { ok: true, value: null };
          } catch (error) {
            return refused("stop_timeout", error instanceof Error ? error.message : String(error));
          }
        case "subscribe":
          if (args.length !== 2 || !isId(args[0]) || !isId(args[1])) return bad();
          return subscribe(caller, args[0], args[1]);
        case "unsubscribe":
          if (args.length !== 1 || !isId(args[0])) return bad();
          return unsubscribe(caller, args[0]);
        default:
          return refused("malformed_call", `unknown method ${method}`);
      }
    },
    drop,
    close() {
      closed = true;
      for (const entry of streams.values()) entry.stream.close();
      streams.clear();
    },
  };
}
