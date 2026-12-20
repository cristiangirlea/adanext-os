import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { App } from "../App";
import type { AttemptUsage } from "../client/api";
import { FakeClient, makeTask } from "../test/fakeClient";
import { Usage } from "./Usage";

afterEach(cleanup);
const unknown: AttemptUsage = { tokens: { status: "unknown", known_attempts: 0 }, cost: { status: "unknown", known_attempts: 0 } };
const reported: AttemptUsage = { tokens: { status: "reported", value: 1234, known_attempts: 1 }, cost: { status: "estimated", value: 0.000012, known_attempts: 1 } };

it("shows separately reported input and output", () => {
  const usage: AttemptUsage = { ...reported, input: { status: "reported", value: 1000, known_attempts: 1 }, output: { status: "reported", value: 234, known_attempts: 1 } };
  render(<Usage task={makeTask({ id: "split", attempt_count: 1, history: { usage, attempts: [], truncated: false } })} />);
  expect(screen.getByText("1,000 (reported)")).toBeTruthy();
  expect(screen.getByText("234 (reported)")).toBeTruthy();
});

it("labels task totals and each attempt, preserves unknown cost and marks requested models", () => {
  render(<Usage task={makeTask({ id:"t1", attempt_count: 2, history: { usage: { ...unknown, tokens: { status: "unknown", known_attempts: 1 } }, truncated: false, attempts: [
    { id: "a2", state: "failed", backend: "codex", model: "x\u202ey", started: "2026-11-23T10:00:00Z", usage: unknown },
    { id: "a1", state: "ended_ok", backend: "claude", model: "m", started: "2026-11-22T10:00:00Z", usage: reported },
  ] } })} />);
  expect(screen.getByText(/1 of 2 attempts have token totals/)).toBeTruthy();
  expect(screen.queryByText(/^\$0(?:\.00)? \(/)).toBeNull();
  fireEvent.click(screen.getByText("Attempt history (2)"));
  const table = screen.getByRole("table", { name: "Recorded attempts" });
  expect(within(table).getByText("1,234 (reported)")).toBeTruthy();
  expect(within(table).getByText("$0.000012 (estimated)")).toBeTruthy();
  expect(within(table).getAllByText("Unknown").length).toBe(6);
  expect(screen.getByText(/requested model/)).toBeTruthy();
  expect(table.querySelector(".hidden-char")).toBeTruthy();
  expect(screen.getByText(/not a subscription invoice/)).toBeTruthy();
});

it("shows an explicit reported zero and explains the display cap", () => {
  render(<Usage task={makeTask({ id:"t1", attempt_count: 101, history: { usage: { tokens: {status:"reported",value:0,known_attempts:101},cost:{status:"reported",value:0,known_attempts:101} }, attempts: [], truncated: true } })} />);
  expect(screen.getByText("0 (reported)")).toBeTruthy();
  expect(screen.getByText("$0 (reported)")).toBeTruthy();
  expect(screen.getByText(/newest 100/)).toBeTruthy();
});

it("opens completed task history through the existing client and scopes task counts", async () => {
  const task = makeTask({ id:"t1", objective:"past task", state:"accepted", attempt_count:2, history:{usage:reported,attempts:[],truncated:false} });
  const client = new FakeClient([task, makeTask({id:"t2",objective:"next task",state:"ready"})]);
  render(<App client={client} />);
  await act(async () => { await Promise.resolve(); });
  expect(screen.getByRole("button", { name: "All (2)" }).getAttribute("aria-pressed")).toBe("true");
  expect(screen.getByRole("button", { name: "Active (1)" })).toBeTruthy();
  expect(screen.getByText(/Tasks recorded in this Ada coordinator/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button",{name:"History (1)"}));
  expect(screen.queryByText("next task")).toBeNull();
  const row = screen.getByText("past task", { selector: "td" }).closest("tr")!;
  expect(row.tabIndex).toBe(0);
  fireEvent.keyDown(row, { key: "Enter" });
  await act(async () => { await Promise.resolve(); });
  expect(client.calls.includes("getTask:t1")).toBe(true);
  expect(within(screen.getByRole("region",{name:"Task usage"})).getByText("1,234 (reported)")).toBeTruthy();
});

it("says why totals stay unknown when attempts lack or share an engine run id", () => {
  render(<Usage task={makeTask({ id: "t1", attempt_count: 2, history: { usage: { tokens: { status: "unknown", known_attempts: 2 }, cost: { status: "unknown", known_attempts: 2 } }, attempts: [], truncated: false, run_ids_unproven: true } })} />);
  expect(screen.getByText(/needs a separate engine run id/)).toBeTruthy();
});
