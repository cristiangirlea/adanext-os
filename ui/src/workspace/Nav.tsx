import type { Task } from "../client/api";
import { useState } from "react";
import { Skeleton } from "../motion/parts";
import { ErrorLine, type Shown } from "./errors";

// Where the read of the project list stands: the empty message waits for its answer.
export type ProjectsRead = { state: "loading" } | { state: "ok" } | { state: "error"; error: Shown };

// The left navigation: each project with its tasks, the active ones first in the order adad
// listed them, then the finished ones. The projects come from adad's list, those with no task yet
// included; a project known only from a task shows its id. The browser has no accounts,
// network access or project settings controls, and opens the signed-in account instead; it
// offers new tasks only to the owner account. The editor has none of the owner's controls.

const finished = new Set(["accepted", "canceled", "failed"]);

export function Nav({
  tasks,
  loaded,
  names,
  projects: listed = [],
  projectsRead = { state: "ok" },
  tasksError = null,
  browser = false,
  editor = false,
  canCreate = !browser,
  selectedId,
  onSelect,
  onImport,
  onRoots,
  onNewTask,
  onAccounts,
  onListener,
  onAccount,
  onProjectSettings,
}: {
  tasks: Task[];
  loaded: boolean;
  names: Record<string, string>;
  projects?: string[];
  projectsRead?: ProjectsRead;
  // The task read's refusal; null while it is pending or once it succeeded.
  tasksError?: Shown | null;
  browser?: boolean;
  // The editor: no import roots, accounts or network access.
  editor?: boolean;
  // Whether this viewer may create tasks: the desktop, and the owner account in the browser.
  canCreate?: boolean;
  selectedId: string | null;
  onSelect: (id: string) => void;
  onImport: () => void;
  onRoots?: () => void;
  onNewTask: (project?: string) => void;
  onAccounts: () => void;
  onListener: () => void;
  onAccount?: () => void;
  // Opens a project's members and default mode; the desktop's only.
  onProjectSettings?: (project: string) => void;
}) {
  const [scope, setScope] = useState<"all" | "active" | "history">("all");
  const finishedCount = tasks.filter((t) => finished.has(t.state)).length;
  const visible = tasks.filter((t) => scope === "all" || (scope === "history") === finished.has(t.state));
  // Under All, every listed project shows, those with no task included; a narrower scope shows
  // only the projects holding one of its tasks.
  const projects: string[] = scope === "all" ? [...listed] : [];
  for (const task of visible) if (!projects.includes(task.project)) projects.push(task.project);
  if (scope === "all") for (const id of Object.keys(names)) if (!projects.includes(id)) projects.push(id);

  return (
    <nav className="nav" id="task-list" aria-label="Projects and tasks">
      <div className="nav-head">
        <span className="wordmark">Ada</span>
        <button type="button" onClick={onImport}>
          Import a repository
        </button>
        {browser ? (
          <>
            <button type="button" className="quiet" onClick={onAccount}>
              Your account
            </button>
            {canCreate && (
              <button type="button" className="quiet" onClick={() => onNewTask()}>
                New task
              </button>
            )}
          </>
        ) : (
          <>
            {!editor && <button type="button" className="quiet" onClick={onRoots}>Import roots</button>}
            <button type="button" className="quiet" onClick={() => onNewTask()}>
              New task
            </button>
            {!editor && (
              <>
                <button type="button" className="quiet" onClick={onAccounts}>
                  Accounts
                </button>
                <button type="button" className="quiet" onClick={onListener}>
                  Network access
                </button>
              </>
            )}
          </>
        )}
      </div>
      {projectsRead.state === "loading" && <Skeleton rows={2} label="Loading projects" />}
      {projectsRead.state === "error" && <ErrorLine error={projectsRead.error} alert={false} />}
      {!loaded && <Skeleton rows={4} label="Loading tasks" />}
      {loaded && !tasksError && tasks.length > 0 && (
        <div className="nav-scope">
          <p className="hint">Tasks recorded in this Ada coordinator, in projects you can access. External Harness runs are not included.</p>
          <div role="group" aria-label="Task scope">
            <button type="button" className="quiet" aria-pressed={scope === "all"} onClick={() => setScope("all")}>All ({tasks.length})</button>
            <button type="button" className="quiet" aria-pressed={scope === "active"} onClick={() => setScope("active")}>Active ({tasks.length - finishedCount})</button>
            <button type="button" className="quiet" aria-pressed={scope === "history"} onClick={() => setScope("history")}>History ({finishedCount})</button>
          </div>
          <p className="hint">History: accepted, failed and canceled tasks. Tasks needing review or recovery stay active.</p>
        </div>
      )}
      {/* The captions show once projects() answers; a task read that failed says nothing of them. */}
      <>
          {loaded && !tasksError && projects.length === 0 && scope !== "all" && <p className="empty">No tasks in this scope.</p>}
          {loaded && !tasksError && projects.length === 0 && scope === "all" && projectsRead.state === "ok" && (
            <p className="empty">{browser ? "You are not a member of any project yet." : "No tasks yet. Import a repository to start one."}</p>
          )}
          {projects.map((project) => {
          const own = visible.filter((t) => t.project === project);
          const ordered = [...own.filter((t) => !finished.has(t.state)), ...own.filter((t) => finished.has(t.state))];
          return (
            <table key={project} className="project">
              <caption>
                <span className="project-name">{names[project] ?? project}</span>
                <span className="project-actions">
                  {canCreate && (
                    <button type="button" className="link add" onClick={() => onNewTask(project)} aria-label={`New task in ${names[project] ?? project}`}>
                      New
                    </button>
                  )}
                  {!browser && onProjectSettings && listed.includes(project) && (
                    <button type="button" className="link add" onClick={() => onProjectSettings(project)} aria-label={`Settings for ${names[project] ?? project}`}>
                      Settings
                    </button>
                  )}
                </span>
              </caption>
              <thead className="visually-hidden">
                <tr>
                  <th scope="col">Objective</th>
                  <th scope="col">State</th>
                </tr>
              </thead>
              <tbody>
                {ordered.length === 0 && loaded && !tasksError && (
                  <tr className="project-empty">
                    <td colSpan={2}>No tasks yet.</td>
                  </tr>
                )}
                {ordered.map((task) => (
                  <tr
                    key={task.id}
                    data-task={task.id}
                    data-finished={finished.has(task.state) || undefined}
                    className={task.id === selectedId ? "selected" : ""}
                    tabIndex={0}
                    aria-selected={task.id === selectedId}
                    onClick={() => onSelect(task.id)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        onSelect(task.id);
                      }
                    }}
                  >
                    <td>{task.objective}</td>
                    <td>
                      <span className={`state state-${task.state}`}>{task.state}</span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          );
        })}
      </>
    </nav>
  );
}
