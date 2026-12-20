import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { makeTask } from "../test/fakeClient";
import { Nav } from "./Nav";

afterEach(cleanup);

const noop = () => {};
const props = { names: { p1: "repo", p2: "empty-repo" }, selectedId: null, onSelect: noop, onImport: noop, onNewTask: noop, onAccounts: noop, onListener: noop };

describe("Nav's task scope", () => {
  it("shows a project with no task only under All, and says when a scope holds none", () => {
    const tasks = [makeTask({ id: "t1", objective: "open work", project: "p1", state: "ready" })];
    render(<Nav {...props} tasks={tasks} loaded projects={["p1", "p2"]} />);
    expect(screen.getByText("empty-repo")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Active (1)" }));
    expect(screen.getByText("open work")).toBeTruthy();
    expect(screen.queryByText("empty-repo")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "History (0)" }));
    expect(screen.getByRole("button", { name: "History (0)" }).getAttribute("aria-pressed")).toBe("true");
    expect(screen.queryByText("open work")).toBeNull();
    expect(screen.getByText("No tasks in this scope.")).toBeTruthy();
  });

  it("offers no scope while there are no tasks, or when the task read failed", () => {
    render(<Nav {...props} tasks={[]} loaded projects={["p1"]} />);
    expect(screen.queryByRole("group", { name: "Task scope" })).toBeNull();
    cleanup();
    const tasks = [makeTask({ id: "t1", objective: "open work", project: "p1" })];
    render(<Nav {...props} tasks={tasks} loaded tasksError={{ code: "forbidden", message: "refused" }} projects={["p1"]} />);
    expect(screen.queryByRole("group", { name: "Task scope" })).toBeNull();
  });
});
