import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { createDispatcher, editorMethods, type Caller } from "./dispatcher";
import { listenFake, readBody } from "./test/fakeAdad";

type RecordValue = Record<string, unknown>;
type Headers = Record<string, string>;
type WireRequest = { method: string | undefined; path: string | undefined; headers: RecordValue; body?: unknown };
type Step = { caller: string; method: unknown; args: unknown; chooseFolder?: string | null; advanceMs?: number;
  stream?: { opened: string[]; closed: string[] } } & (
  { local: unknown } | {
    request: RecordValue;
    response: { status: number; headers: Headers; json: unknown } | { status: number; headers: Headers; text: string };
    result: unknown;
  }
);
type Scenario = { name: string; distinct?: string[]; steps: Step[] };
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
const folder = process.platform === "win32" ? "C:\\work\\repo" : "/work/repo";
const requestHeaders = ["Accept", "Content-Type", "If-Match", "Idempotency-Key"];

function record(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function fields(value: unknown, required: string[], optional: string[] = []): RecordValue {
  expect(record(value)).toBe(true);
  const object = value as RecordValue;
  for (const key of required) expect(Object.hasOwn(object, key), `missing field ${key}`).toBe(true);
  for (const key of Object.keys(object)) expect([...required, ...optional], `unknown field ${key}`).toContain(key);
  return object;
}

function strings(value: unknown): asserts value is string[] {
  expect(Array.isArray(value) && value.every(item => typeof item === "string")).toBe(true);
}

function bridgeResult(value: unknown): void {
  expect(record(value)).toBe(true);
  if ((value as RecordValue).ok === true) {
    fields(value, ["ok", "value"]);
  } else {
    const result = fields(value, ["ok", "error"]);
    expect(result.ok).toBe(false);
    const error = fields(result.error, ["code", "status", "message"], ["request_id", "details"]);
    expect(typeof error.code).toBe("string");
    expect(typeof error.message).toBe("string");
    expect(Number.isInteger(error.status)).toBe(true);
    if ("request_id" in error) expect(typeof error.request_id).toBe("string");
    if ("details" in error) expect(record(error.details)).toBe(true);
  }
}

function readContract(): { editorMethods: string[]; scenarios: Scenario[] } {
  const contents: unknown = JSON.parse(readFileSync(new URL("../../clients/editor-contract.json", import.meta.url), "utf8"));
  const contract = fields(contents, ["editorMethods", "scenarios"]);
  strings(contract.editorMethods);
  expect(Array.isArray(contract.scenarios)).toBe(true);
  for (const raw of contract.scenarios as unknown[]) {
    const scenario = fields(raw, ["name", "steps"], ["distinct"]);
    expect(typeof scenario.name).toBe("string");
    if ("distinct" in scenario) strings(scenario.distinct);
    expect(Array.isArray(scenario.steps) && scenario.steps.length > 0).toBe(true);
    for (const rawStep of scenario.steps as unknown[]) {
      const local = record(rawStep) && Object.hasOwn(rawStep, "local");
      const step = fields(rawStep, ["caller", "method", "args", ...(local ? ["local"] : ["request", "response", "result"])],
        ["chooseFolder", "advanceMs", "stream"]);
      expect(typeof step.caller).toBe("string");
      if ("chooseFolder" in step) expect(step.chooseFolder === null || typeof step.chooseFolder === "string").toBe(true);
      if ("advanceMs" in step) expect(Number.isSafeInteger(step.advanceMs) && Number(step.advanceMs) >= 0).toBe(true);
      if ("stream" in step) {
        const stream = fields(step.stream, ["opened", "closed"]);
        strings(stream.opened);
        strings(stream.closed);
      }
      if (local) {
        bridgeResult(step.local);
      } else {
        const request = fields(step.request, ["method", "path", "headers"], ["body", "bodyText"]);
        expect(typeof request.method).toBe("string");
        if ("bodyText" in request) expect(typeof request.bodyText).toBe("string");
        fields(request.headers, requestHeaders);
        const text = record(step.response) && Object.hasOwn(step.response, "text");
        const response = fields(step.response, ["status", "headers", text ? "text" : "json"]);
        expect(Number.isInteger(response.status) && Number(response.status) >= 200 && Number(response.status) <= 599).toBe(true);
        expect(record(response.headers) && Object.values(response.headers).every(value => typeof value === "string")).toBe(true);
        if (text) expect(typeof response.text).toBe("string");
        bridgeResult(step.result);
      }
    }
  }
  return { editorMethods: contract.editorMethods, scenarios: contract.scenarios as Scenario[] };
}

// Contract envelopes have fixed fields. API payloads are ordinary JSON with two reserved directives.
class Bindings {
  private readonly values = new Map<string, string>();

  resolve(value: unknown, match = false): unknown {
    if (value === "<folder>") return folder;
    if (Array.isArray(value)) return value.map(item => this.resolve(item, match));
    if (!record(value)) return value;
    if ("$ref" in value) {
      fields(value, ["$ref"]);
      return this.get(value.$ref);
    }
    if ("$match" in value) {
      expect(match, "match directives belong in expectations").toBe(true);
      fields(value, ["$match", "bind"]);
      expect(value.$match).toBe("uuid");
      expect(typeof value.bind).toBe("string");
      return value;
    }
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, this.resolve(item, match)]));
  }

  compare(actual: unknown, expected: unknown): void {
    this.compareResolved(actual, this.resolve(expected, true));
  }

  private compareResolved(actual: unknown, expected: unknown): void {
    if (record(expected) && "$match" in expected) {
      expect(typeof actual).toBe("string");
      expect(actual).toMatch(uuid);
      const name = expected.bind as string;
      expect(this.values.has(name), `duplicate binding ${name}`).toBe(false);
      this.values.set(name, actual as string);
    } else if (Array.isArray(expected)) {
      expect(Array.isArray(actual)).toBe(true);
      const items = actual as unknown[];
      expect(items).toHaveLength(expected.length);
      expected.forEach((value, index) => this.compareResolved(items[index], value));
    } else if (record(expected)) {
      const object = fields(actual, Object.keys(expected));
      for (const key of Object.keys(expected)) this.compareResolved(object[key], expected[key]);
    } else {
      expect(actual).toEqual(expected);
    }
  }

  distinct(names: string[]): void {
    expect(new Set(names.map(name => this.get(name))).size).toBe(names.length);
  }

  private get(name: unknown): string {
    expect(typeof name).toBe("string");
    const value = this.values.get(name as string);
    expect(value, `unbound name ${String(name)}`).toBeDefined();
    return value!;
  }
}

async function runScenario(scenario: Scenario): Promise<void> {
  const bindings = new Bindings();
  const requests: { request: WireRequest; bodyText: string }[] = [];
  let reply: { status: number; headers: Headers; body: string } | undefined;
  const fake = await listenFake((req, res) => {
    const scripted = reply;
    void readBody(req).then(body => {
      const request: WireRequest = {
        method: req.method,
        path: req.url,
        headers: Object.fromEntries(requestHeaders.map(name => [name, req.headers[name.toLowerCase()] ?? null])),
        ...(body.length ? { body: JSON.parse(body) as unknown } : {}),
      };
      requests.push({ request, bodyText: body });
      if (scripted) {
        const headers = { ...scripted.headers };
        if (!Object.keys(headers).some(name => name.toLowerCase() === "transfer-encoding")) {
          headers["Content-Length"] = String(Buffer.byteLength(scripted.body));
        }
        res.writeHead(scripted.status, headers).end(scripted.body);
      }
      else res.writeHead(500).end();
    }).catch(error => res.destroy(error as Error));
  });
  let now = 0;
  let pick: string | null = null;
  const picks: { caller: string; title: string }[] = [];
  const opened: string[] = [];
  const closed: string[] = [];
  const dispatcher = createDispatcher({
    socketPath: fake.socketPath,
    allow: editorMethods,
    chooseFolder: async (caller: Caller, title) => {
      picks.push({ caller: caller.id, title });
      return pick;
    },
    now: () => now,
    openStream: ({ attemptId }) => {
      opened.push(attemptId);
      return { close: () => { closed.push(attemptId); } };
    },
  });
  try {
    for (const [index, step] of scenario.steps.entries()) {
      try {
        now += step.advanceMs ?? 0;
        pick = bindings.resolve(step.chooseFolder ?? null) as string | null;
        requests.length = picks.length = opened.length = closed.length = 0;
        if ("local" in step) {
          reply = undefined;
        } else {
          const response = step.response;
          reply = { status: response.status, headers: response.headers,
            body: "text" in response ? response.text : JSON.stringify(bindings.resolve(response.json)) };
        }
        const caller: Caller = { id: step.caller, alive: () => true, push: () => {} };
        const requestCount = fake.requests.length;
        const result = await dispatcher.handle(caller, step.method, bindings.resolve(step.args));
        if ("local" in step) {
          expect(fake.requests).toHaveLength(requestCount);
          expect(requests).toEqual([]);
          bindings.compare(result, step.local);
        } else {
          expect(fake.requests).toHaveLength(requestCount + 1);
          expect(requests).toHaveLength(1);
          const { bodyText, ...expected } = step.request;
          if (bodyText !== undefined) expect(requests[0]!.bodyText).toBe(bodyText);
          bindings.compare(requests[0]!.request, expected);
          bindings.compare(result, step.result);
        }
        expect(picks).toEqual("chooseFolder" in step ? [{ caller: step.caller, title: "Import a repository" }] : []);
        expect({ opened, closed }).toEqual(step.stream ?? { opened: [], closed: [] });
      } catch (error) {
        throw new Error(`step ${index + 1} (${step.caller}: ${String(step.method)})`, { cause: error });
      }
    }
    bindings.distinct(scenario.distinct ?? []);
  } finally {
    dispatcher.close();
    await fake.close();
  }
}

const contract = readContract();
describe("shared editor contract", () => {
  it("lists the editor methods exactly once", () => {
    expect(contract.editorMethods.slice().sort()).toEqual([...editorMethods].sort());
  });
  for (const scenario of contract.scenarios) it(scenario.name, () => runScenario(scenario));
});
