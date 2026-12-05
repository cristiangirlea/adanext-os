import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Root } from "./browser/Gate";
import { noticePollMs } from "./settings/Notices";
import { FakeClient, makeTask } from "./test/fakeClient";

// The editor's channel (M4c.3): signed in like the desktop, without the owner's or the desktop's
// own controls, and with a banner that reads nothing.

async function flush(times = 4): Promise<void> {
  for (let i = 0; i < times; i++) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const ownerOnly = ["Import roots", "Accounts", "Network access", "Quit Ada and stop work", "Your account", "Leave", "Stop Ada's work"];

describe("the editor's channel", () => {
  it("opens the workspace with no sign-in page and none of the owner's or the desktop's own controls", async () => {
    const client = new FakeClient([makeTask({ id: "t1", objective: "fix the build", project: "p1" })], "editor");
    client.projectList = [{ id: "p1", name: "repo", role: "owner", created: "", default_mode: "auto" }];
    render(<Root client={client} />);
    await flush();
    expect(screen.queryByRole("heading", { name: "Sign in" })).toBeNull();
    expect(client.calls).not.toContain("account");
    expect(screen.getByRole("button", { name: "New task" })).toBeTruthy();
    for (const name of ownerOnly) expect(screen.queryByRole("button", { name }), name).toBeNull();
    expect(screen.queryByRole("button", { name: /^Settings for/ })).toBeNull();

    fireEvent.keyDown(window, { key: "p", ctrlKey: true });
    await flush();
    const actions = screen.getAllByRole("option").map((o) => o.textContent ?? "");
    for (const label of ["Manage import roots", "Manage accounts and sessions", "Set up network access", "Your account and sessions"]) {
      expect(actions.some((a) => a.includes(label)), label).toBe(false);
    }
    expect(actions.some((a) => a.includes("Create a task"))).toBe(true);
  });

  it("tells the shell each task the user opens", async () => {
    const client = new FakeClient([makeTask({ id: "t1", objective: "fix the build", project: "p1" }), makeTask({ id: "t2", objective: "add a test", project: "p1" })], "editor");
    client.projectList = [{ id: "p1", name: "repo", role: "owner", created: "", default_mode: "auto" }];
    render(<Root client={client} />);
    await flush();
    expect(client.calls.filter((c) => c.startsWith("opened:"))).toEqual([]);
    fireEvent.click(screen.getByText("add a test", { selector: "td" }));
    await flush();
    fireEvent.click(screen.getByText("fix the build", { selector: "td" }));
    await flush();
    // Opened again while already open: the shell hears of it again, as it may follow another task by then.
    fireEvent.click(screen.getByText("fix the build", { selector: "td" }));
    await flush();
    expect(client.calls.filter((c) => c.startsWith("opened:"))).toEqual(["opened:t2", "opened:t1", "opened:t1"]);
  });

  it("never reads the listener for its banner, at mount or on any poll", async () => {
    vi.useFakeTimers();
    const client = new FakeClient([], "editor");
    render(<Root client={client} />);
    await flush();
    for (let i = 0; i < 3; i++) {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(noticePollMs);
      });
    }
    expect(client.calls).not.toContain("listener");
    expect(client.calls).not.toContain("pollAccount");
  });
});
