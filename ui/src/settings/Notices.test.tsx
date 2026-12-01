import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import { Root } from "../browser/Gate";
import { AdaError, type Notice, type NoticeKind } from "../client/api";
import { createHttpsClient } from "../client/adapters/https";
import { FakeAdad } from "../test/fakeAdad";
import { FakeClient, listenerStatus, makeCertificate, makeIssuance, makeNotice } from "../test/fakeClient";
import { Listener } from "./Listener";
import { noticePollMs } from "./Notices";

// M4b.8's UI: the Let's Encrypt section of Network access, the desktop's banner from
// GET /v1/listener, the owner's browser banner from GET /v1/account polled with Ada-Poll, and
// the setup note about resolvers that drop private answers.

const zone = "0123456789abcdef0123456789abcdef";
const kinds: NoticeKind[] = ["renewal_failed", "expiry_warning", "foreign_record", "cleanup_pending", "token_refused"];
const all: Notice[] = kinds.map((kind) => makeNotice({ kind, message: `message for ${kind}` }));
const bannerKinds = ["renewal_failed", "expiry_warning", "token_refused"];

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

async function flush(times = 4): Promise<void> {
  for (let i = 0; i < times; i++) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

async function open(c: FakeClient): Promise<HTMLElement> {
  render(<Listener client={c} onClose={() => {}} />);
  await flush();
  return screen.getByRole("dialog", { name: "Network access" });
}

function section(d: HTMLElement): HTMLElement {
  return within(d).getByRole("region", { name: "Certificate from Let's Encrypt" });
}

function banner(): HTMLElement | null {
  return screen.queryByRole("complementary", { name: "Certificate notices" });
}

function shownKinds(list: HTMLElement): string[] {
  return [...list.querySelectorAll("li")].map((li) => li.getAttribute("data-kind") ?? "");
}

describe("the Let's Encrypt section", () => {
  it("renders the issuance state, last success, next renewal and every notice kind", async () => {
    const c = new FakeClient();
    c.listenerStatus = {
      ...listenerStatus({ enabled: true, address: "192.0.2.20:8443", name: "home.adanext.si" }, makeCertificate()),
      issuance: makeIssuance({
        enabled: true,
        zone_id: zone,
        token_installed_at: "2026-11-30T10:00:00Z",
        state: "failed",
        last_success: "2026-11-01T10:00:00Z",
        next_renewal: "2026-12-01T11:00:00Z",
        notices: [...all.slice(0, 1).map((n) => ({ ...n, step: "validation" as const, next_retry: "2026-12-01T09:00:00Z" })), ...all.slice(1)],
      }),
    };
    const s = section(await open(c));
    const issuance = s.querySelector("dl")!;
    expect(issuance.textContent).toContain("The last try failed");
    const times = [...issuance.querySelectorAll("time")].map((t) => t.getAttribute("datetime"));
    expect(times).toEqual(["2026-11-30T10:00:00Z", "2026-11-01T10:00:00Z", "2026-12-01T11:00:00Z"]);
    const list = within(s).getByRole("list", { name: "Issuance notices" });
    expect(shownKinds(list)).toEqual(kinds);
    for (const kind of kinds) expect(list.textContent).toContain(`message for ${kind}`);
    const failed = list.querySelector('[data-kind="renewal_failed"]')!;
    expect(failed.textContent).toContain("Certificate renewal failed");
    expect(failed.textContent).toContain("Step: validation");
    expect(failed.querySelector("time")?.getAttribute("datetime")).toBe("2026-12-01T09:00:00Z");
    expect((within(s).getByLabelText("Zone id") as HTMLInputElement).value).toBe(zone);
  });

  it("shows no notices, no last success and no renewal while issuance is off", async () => {
    const s = section(await open(new FakeClient()));
    expect(s.querySelector("dl")!.textContent).toContain("Off");
    expect(s.textContent).toContain("Not installed");
    expect(s.textContent).toContain("None yet");
    expect(s.textContent).toContain("Not scheduled");
    expect(s.textContent).toContain("No notices.");
    expect(within(s).getByRole("button", { name: "Remove token" })).toHaveProperty("disabled", true);
  });

  it("installs a token for the typed zone, which must be 32 hex characters first", async () => {
    const c = new FakeClient();
    const s = section(await open(c));
    const choose = within(s).getByRole("button", { name: "Choose token file…" });
    expect(choose).toHaveProperty("disabled", true);
    fireEvent.change(within(s).getByLabelText("Zone id"), { target: { value: "not-a-zone" } });
    expect(choose).toHaveProperty("disabled", true);
    expect(s.textContent).toContain("32 hexadecimal characters");
    fireEvent.change(within(s).getByLabelText("Zone id"), { target: { value: ` ${zone} ` } });
    expect(choose).toHaveProperty("disabled", false);
    fireEvent.click(choose);
    await flush();
    expect(c.args.installDnsToken).toEqual([[zone]]);
    expect(s.textContent).toContain("Issuing a certificate");
    expect(within(s).getByRole("button", { name: "Remove token" })).toHaveProperty("disabled", false);
  });

  it("changes nothing when the owner cancels the token dialog, and shows a refused token", async () => {
    const c = new FakeClient();
    c.chosenToken = false;
    const d = await open(c);
    const s = section(d);
    fireEvent.change(within(s).getByLabelText("Zone id"), { target: { value: zone } });
    fireEvent.click(within(s).getByRole("button", { name: "Choose token file…" }));
    await flush();
    expect(c.calls).toContain("installDnsToken");
    expect(s.textContent).toContain("Not installed");
    expect(d.querySelector(".error")).toBeNull();
    c.refuse.installDnsToken = new AdaError("token_invalid", 400, "the token must be 20 to 200 letters, digits, dashes or underscores");
    fireEvent.click(within(s).getByRole("button", { name: "Choose token file…" }));
    await flush();
    expect(d.querySelector(".error")?.textContent).toContain("20 to 200 letters");
  });

  it("removes the token", async () => {
    const c = new FakeClient();
    c.listenerStatus = { ...c.listenerStatus, issuance: makeIssuance({ enabled: true, zone_id: zone, token_installed_at: "2026-11-30T10:00:00Z", state: "idle" }) };
    const s = section(await open(c));
    fireEvent.click(within(s).getByRole("button", { name: "Remove token" }));
    await flush();
    expect(c.calls).toContain("removeDnsToken");
    expect(s.textContent).toContain("Not installed");
    expect(within(s).getByRole("button", { name: "Remove token" })).toHaveProperty("disabled", true);
  });

  it("carries the setup note about resolvers that drop private answers", async () => {
    const d = await open(new FakeClient());
    const notes = within(d).getAllByRole("note").map((n) => n.textContent);
    expect(notes).toContain(
      "If a computer on your network cannot open https://home.adanext.si, its router or resolver may drop public answers that hold private addresses. Add an entry for home.adanext.si and preview.home.adanext.si with this computer's address to the router's local DNS, or to each computer's hosts file; the certificate stays valid.",
    );
  });
});

describe("the desktop's banner", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  it("shows renewal_failed, expiry_warning and token_refused from GET /v1/listener, at start and every minute", async () => {
    const c = new FakeClient();
    c.listenerStatus = { ...c.listenerStatus, issuance: makeIssuance({ notices: all }) };
    render(<App client={c} />);
    await flush();
    expect(c.calls.filter((m) => m === "listener")).toHaveLength(1);
    const shown = banner()!;
    expect(shownKinds(shown)).toEqual(bannerKinds);
    expect(shown.textContent).toContain("message for renewal_failed");
    expect(shown.textContent).not.toContain("message for foreign_record");

    c.listenerStatus = { ...c.listenerStatus, issuance: makeIssuance({ notices: [all[1]!] }) };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(noticePollMs);
    });
    expect(c.calls.filter((m) => m === "listener")).toHaveLength(2);
    expect(shownKinds(banner()!)).toEqual(["expiry_warning"]);

    c.listenerStatus = { ...c.listenerStatus, issuance: makeIssuance() };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(noticePollMs);
    });
    expect(banner()).toBeNull();
    // The desktop never polls the network's account route.
    expect(c.calls).not.toContain("pollAccount");
    expect(c.calls).not.toContain("account");
  });

  it("shows no banner for an empty list, or for notices the banner leaves to the settings", async () => {
    const c = new FakeClient();
    render(<App client={c} />);
    await flush();
    expect(banner()).toBeNull();
    cleanup();
    c.listenerStatus = { ...c.listenerStatus, issuance: makeIssuance({ notices: [all[2]!, all[3]!] }) };
    render(<App client={c} />);
    await flush();
    expect(banner()).toBeNull();
  });
});

describe("the browser's banner", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  async function signedIn(owner: boolean): Promise<FakeAdad> {
    const adad = new FakeAdad();
    adad.signedIn = { id: owner ? "local" : "u1", name: owner ? "owner" : "sam", owner, password_allowed: false };
    adad.accountNotices = [all[0]!];
    render(<Root client={createHttpsClient({ fetch: adad.fetch, EventSource: adad.EventSource })} />);
    await flush(8);
    return adad;
  }
  const accountReads = (adad: FakeAdad) => adad.requests.filter((r) => r.method === "GET" && r.url === "/v1/account");

  it("reads GET /v1/account every minute with Ada-Poll: 1 through the HTTPS adapter and shows the notices", async () => {
    const adad = await signedIn(true);
    // The sign-in's read refreshes the session as before; it carries no poll header.
    expect(accountReads(adad).map((r) => r.headers["ada-poll"])).toEqual([undefined]);
    expect(shownKinds(banner()!)).toEqual(["renewal_failed"]);

    adad.accountNotices = [all[1]!, all[2]!];
    await act(async () => {
      await vi.advanceTimersByTimeAsync(noticePollMs);
    });
    expect(accountReads(adad).map((r) => r.headers["ada-poll"])).toEqual([undefined, "1"]);
    // The browser shows every notice it is given.
    expect(shownKinds(banner()!)).toEqual(["expiry_warning", "foreign_record"]);

    adad.accountNotices = [];
    await act(async () => {
      await vi.advanceTimersByTimeAsync(noticePollMs);
    });
    expect(accountReads(adad).map((r) => r.headers["ada-poll"])).toEqual([undefined, "1", "1"]);
    expect(banner()).toBeNull();
    // The owner channel's listener route is never asked from the browser.
    expect(adad.requests.some((r) => r.url.startsWith("/v1/listener"))).toBe(false);
  });

  it("gives a non-owner an empty list and no banner, and does not poll for one", async () => {
    const adad = await signedIn(false);
    expect(banner()).toBeNull();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(noticePollMs * 2);
    });
    expect(banner()).toBeNull();
    expect(accountReads(adad).filter((r) => r.headers["ada-poll"] === "1")).toHaveLength(0);
  });
});
