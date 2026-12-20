import { useCallback, useEffect, useRef, useState, type CSSProperties } from "react";
import { AdaError, type AdaClient, type AttemptEvent, type Capabilities, type Changes, type ExecutionPolicy, type NewTask, type ProjectSummary, type SignedInAccount, type StopCounts, type StopResult, type Task, type TaskState } from "./client/api";
import { AccountPage } from "./browser/AccountPage";
import { signedOut } from "./browser/session";
import { setMotion, useMotionOn } from "./motion/effects";
import { BusyButton } from "./motion/parts";
import { CommandPalette, type QuickAction } from "./palette/CommandPalette";
import { ResizeHandle } from "./resize/ResizeHandle";
import { Accounts } from "./settings/Accounts";
import { Listener } from "./settings/Listener";
import { NoticeBanner, useShellNotices } from "./settings/Notices";
import { ProjectSettings } from "./settings/ProjectSettings";
import { currentTheme, setTheme, themeNames, themes, type Theme } from "./theme/theme";
import { Marked, PathText } from "./text/Marked";
import { Activity } from "./workspace/Activity";
import { DecisionPanel } from "./workspace/Decision";
import { ErrorLine, shown, type Shown } from "./workspace/errors";
import { ImportRoots } from "./settings/ImportRoots";
import { RootChooser } from "./workspace/RootChooser";
import { ImportFlow } from "./workspace/ImportFlow";
import { Nav, type ProjectsRead } from "./workspace/Nav";
import { defaultPolicy } from "./workspace/policy";
import { PolicyPicker } from "./workspace/PolicyPicker";
import { Review } from "./workspace/Review";
import { SnapshotTask } from "./workspace/SnapshotTask";
import { changedCounts, StopAsk } from "./workspace/StopAsk";
import { TaskForm } from "./workspace/TaskForm";
import { WorkArea } from "./workspace/WorkArea";
import { Usage } from "./workspace/Usage";

// The workspace (plan section 3, "Workspace UI"): projects and tasks on the left, the selected
// task with its review and activity in the middle, its changes, checks and files in a resizable
// work area on the right, and the status bar along the bottom.
//
// The coordinator owns a task's state and revision: once started, the executor moves it on its
// own, and an engine event says nothing authoritative about the task. So the view reads the task
// back (getTask) whenever its stream delivers or reconnects, after a stale-revision refusal, and
// on a poll while any task is in a state the executor advances by itself.

// The desktop's own account id: not read yet, being read, known, or a failed read to show.
type OwnerLookup = { state: "unknown" } | { state: "reading" } | { state: "known"; id: string } | { state: "failed"; attempt: string; error: Shown };

// The states the coordinator leaves on its own; the others change only on a request from here.
const activeStates = new Set<TaskState>(["preparing", "running", "verifying", "cancel_requested", "interrupted"]);
const reviewStates = new Set<TaskState>(["awaiting_review", "accepted", "failed", "canceled"]);
const pollMs = 2000;
const refreshLimit = 4;
// Pane widths in pixels; the handle's step is the resize component's default.
const navWidth = { start: 300, min: 220, max: 520 };
const workWidth = { start: 520, min: 320, max: 1100 };

// In the browser (the network channel) the app shows the signed-in account and "Leave", and
// leaves out what only the owner's desktop does: import, accounts, network access, project
// settings, the experience card and "Quit Ada and stop work". The owner account keeps the create
// and start controls and its own stop there; adad refuses those to every other account. The
// editor (M4c) is signed in like the desktop, without import roots, accounts, network access,
// project settings or any stop: those stay in the desktop.
export function App({ client, account, onLeave }: { client: AdaClient; account?: SignedInAccount; onLeave?: () => void }) {
  const browser = client.channel === "network";
  const editor = client.channel === "editor";
  const ownerBrowser = browser && account?.owner === true;
  // Who may create, start and stop: the desktop (the owner's channel) and the owner account.
  const owner = !browser || ownerBrowser;
  const [tasks, setTasks] = useState<Task[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [attempts, setAttempts] = useState<Record<string, string>>({});
  // The policy each attempt was started with from this window; adad's task answer does not say.
  const [ranWith, setRanWith] = useState<Record<string, ExecutionPolicy>>({});
  // The policy chosen for a task's next start, from its creation form or the picker.
  const [nextPolicy, setNextPolicy] = useState<Record<string, ExecutionPolicy>>({});
  const [events, setEvents] = useState<AttemptEvent[]>([]);
  const [stream, setStream] = useState<string>("");
  const [error, setError] = useState<Shown | null>(null);
  const [stopResult, setStopResult] = useState<StopResult | null>(null);
  // The counts the owner is asked to confirm; changed once they moved under a confirmation.
  const [stopAsk, setStopAsk] = useState<{ counts: StopCounts; changed: boolean } | null>(null);
  const quitting = useRef(false);
  const asking = useRef(false);
  const [settingsOf, setSettingsOf] = useState<string | null>(null);
  // The owner account's id, read on the desktop only when a decision needs it.
  const [ownerLookup, setOwnerLookup] = useState<OwnerLookup>({ state: "unknown" });
  const [deciding, setDeciding] = useState<"" | "allow" | "deny">("");
  const [matrix, setMatrix] = useState<Capabilities | null>(null);
  const [names, setNames] = useState<Record<string, string>>({});
  const [projects, setProjects] = useState<ProjectSummary[]>([]);
  const [projectsRead, setProjectsRead] = useState<ProjectsRead>({ state: "loading" });
  const [accountOpen, setAccountOpen] = useState(false);
  const [rootsOpen, setRootsOpen] = useState(false);
  const [importing, setImporting] = useState(false);
  const [accounts, setAccounts] = useState(false);
  const [listener, setListener] = useState(false);
  const [formProject, setFormProject] = useState("");
  // Counts the "New task" openings: each opens a fresh form with its first field focused.
  const [formOpened, setFormOpened] = useState(0);
  const [reviewed, setReviewed] = useState<Changes | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [tasksError, setTasksError] = useState<Shown | null>(null);
  const [pressed, setPressed] = useState<string | null>(null);
  const [theme, setThemeShown] = useState<Theme>(currentTheme);
  const motionOn = useMotionOn();
  const [width, setWidth] = useState(navWidth.start);
  const [work, setWork] = useState(workWidth.start);
  const notices = useShellNotices(client, account);

  const selected = tasks.find((task) => task.id === selectedId) ?? null;
  const attemptId = selected?.attempt?.id ?? (selected ? attempts[selected.id] : undefined);
  const policy = (selected && nextPolicy[selected.id]) || defaultPolicy(matrix);

  // A reply never moves a task backwards: a refresh sent before a request may answer after it.
  const replace = useCallback((task: Task) => {
    setTasks((current) => current.map((t) => (t.id === task.id && task.revision >= t.revision ? task : t)));
  }, []);

  // refresh reads one task back from the coordinator: one read per task and refreshLimit in all
  // are in flight, the rest wait their turn in order. A trigger during a task's read asks for one
  // more read after it, since that answer may predate what triggered it. A failure is shown; a
  // success clears nothing.
  const reading = useRef(new Set<string>());
  const again = useRef(new Set<string>());
  const waiting = useRef<string[]>([]);
  const refresh = useCallback(
    async (id: string) => {
      if (reading.current.has(id)) {
        again.current.add(id);
        return;
      }
      if (reading.current.size >= refreshLimit) {
        if (!waiting.current.includes(id)) waiting.current.push(id);
        return;
      }
      reading.current.add(id);
      try {
        replace(await client.getTask(id));
      } catch (e) {
        if (!quitting.current) setError(shown(e));
      } finally {
        reading.current.delete(id);
        if (again.current.delete(id) && !waiting.current.includes(id)) waiting.current.push(id);
        const next = waiting.current.shift();
        if (next !== undefined) void refresh(next);
      }
    },
    [client, replace],
  );

  // run performs one request and shows its refusal. After stale_revision the coordinator has
  // moved the task on; it is read back so the next request carries the current revision. A
  // named button shows busy until its request answers.
  const run = useCallback(
    async (action: () => Promise<void>, taskId?: string, button?: string) => {
      setError(null);
      if (button) setPressed(button);
      try {
        await action();
      } catch (e) {
        setError(shown(e));
        if (taskId !== undefined && e instanceof AdaError && e.code === "stale_revision") void refresh(taskId);
      } finally {
        if (button) setPressed((current) => (current === button ? null : current));
      }
    },
    [refresh],
  );

  useEffect(() => {
    void run(async () => {
      try {
        const listed = await client.listTasks();
        // A task created or read while the listing was on its way is newer than the listing: keep
        // it, and keep the higher revision of a task both hold. At the same revision the held one
        // stays: it has the history the listing leaves out.
        setTasks((current) => {
          const merged = listed.map((task) => {
            const held = current.find((t) => t.id === task.id);
            return held && held.revision >= task.revision ? held : task;
          });
          return [...merged, ...current.filter((t) => !listed.some((task) => task.id === t.id))];
        });
      } catch (e) {
        setTasksError(shown(e));
        throw e;
      } finally {
        setLoaded(true);
      }
    });
  }, [client, run]);

  // Every project the user is a member of, those with no task yet included.
  const readProjects = useCallback(() => {
    client.projects().then(
      (listed) => {
        setProjects(listed);
        setProjectsRead({ state: "ok" });
      },
      (e: unknown) => setProjectsRead({ state: "error", error: shown(e) }),
    );
  }, [client]);
  useEffect(readProjects, [readProjects]);

  // The capability matrix feeds every policy picker; without it the pickers offer the modes
  // with no cells and readonly still preselected.
  useEffect(() => {
    let live = true;
    client.capabilities().then(
      (m) => live && setMatrix(m),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [client]);

  // The stop asks first: the counts, then a stop with the count of other users' work the owner
  // confirmed. A count that moved meanwhile is shown and asked again; nothing stopped.
  const quit = useCallback(() => {
    if (asking.current || quitting.current) return;
    asking.current = true;
    void run(async () => {
      try {
        setStopAsk({ counts: await client.stopCounts(), changed: false });
      } finally {
        asking.current = false;
      }
    }, undefined, "stop-read");
  }, [client, run]);
  const confirmStop = () => {
    if (!stopAsk || quitting.current) return;
    quitting.current = true;
    const others = stopAsk.counts.others_running + stopAsk.counts.others_queued;
    void run(async () => {
      try {
        const result = await client.stop(others);
        setStopAsk(null);
        setStopResult(result);
      } catch (e) {
        quitting.current = false;
        if (e instanceof AdaError && e.code === "stop_count_changed") {
          setStopAsk({ counts: changedCounts(e.details) ?? (await client.stopCounts()), changed: true });
          return;
        }
        throw e;
      }
    }, undefined, "stop");
  };
  useEffect(() => client.onQuitRequested(quit), [client, quit]);
  // The result has been rendered before main waits for exit and closes the shell; the browser
  // has no shell to close.
  useEffect(() => {
    if (stopResult && !browser && !editor) void run(() => client.finishQuit());
  }, [client, stopResult, run, browser, editor]);

  useEffect(() => {
    if (!attemptId || selectedId === null) return;
    const taskId = selectedId;
    setEvents([]);
    setStream("");
    const unsubscribe = client.subscribeEvents(attemptId, (message) => {
      switch (message.type) {
        case "event":
          setEvents((current) => [...current, message.event]);
          void refresh(taskId);
          break;
        case "reset":
          setEvents([]);
          break;
        case "status":
          setStream(message.code ? `${message.status} (${message.code})` : message.status);
          if (message.status === "connected") void refresh(taskId);
          break;
      }
    });
    return () => {
      unsubscribe();
      setEvents([]);
      setStream("");
    };
  }, [client, attemptId, selectedId, refresh]);

  // While any task is in a state the executor advances on its own, read those tasks back every
  // pollMs; the poll stops once none is.
  const activeIds = tasks
    .filter((task) => activeStates.has(task.state))
    .map((task) => task.id)
    .join(",");
  useEffect(() => {
    if (activeIds === "" || stopResult) return;
    const ids = activeIds.split(",");
    const timer = setInterval(() => {
      for (const id of ids) void refresh(id);
    }, pollMs);
    return () => clearInterval(timer);
  }, [activeIds, refresh, stopResult]);

  const created = useCallback(
    async (input: NewTask, chosen: ExecutionPolicy) => {
      const task = await client.createTask(input);
      setTasks((current) => [...current, task]);
      setNextPolicy((current) => ({ ...current, [task.id]: chosen }));
      setSelectedId(task.id);
      client.taskOpened?.(task.id);
    },
    [client],
  );

  // The editor's status bar follows the task the user opens here, each time it is opened. The
  // list carries no attempt history, so opening a task reads it.
  const select = (id: string) => {
    setSelectedId(id);
    client.taskOpened?.(id);
    void refresh(id);
  };
  // A task chosen in the palette comes with the record the palette read, which this list may not
  // hold yet (another window created it) or hold at an older revision. Merge it, open it, and read
  // it back so the list is current.
  const selectTask = (task: Task) => {
    setTasks((current) =>
      current.some((t) => t.id === task.id) ? current.map((t) => (t.id === task.id && task.revision >= t.revision ? task : t)) : [...current, task],
    );
    setSelectedId(task.id);
    client.taskOpened?.(task.id);
    void refresh(task.id);
  };
  const newTask = (project?: string) => {
    setSelectedId(null);
    setFormProject(project ?? "");
    setFormOpened((n) => n + 1);
  };
  const started = useCallback(
    (task: Task, attempt: string, used: ExecutionPolicy) => {
      replace(task);
      setAttempts((current) => ({ ...current, [task.id]: attempt }));
      setRanWith((current) => ({ ...current, [attempt]: used }));
    },
    [replace],
  );
  const cancel = (task: Task) =>
    void run(
      async () => {
        replace(await client.cancel(task.id, task.revision));
        await refresh(task.id);
      },
      task.id,
      "cancel",
    );
  // A pending attempt's decision, which adad shows only to its actor and the project's owners:
  // its actor may allow or deny it, anyone else adad shows it to may only deny it.
  const decision = selected?.attempt?.state === "pending" ? (selected.attempt.decision ?? null) : null;
  // The desktop's viewer is the owner account; no local route names the caller, so its id comes
  // from the accounts list, read only while a decision is shown.
  // A failed read is kept apart from a known id: it is shown, and read again on "Try again" or
  // when another attempt's decision is shown.
  const decisionAttempt = !browser && decision?.required === true ? selected!.attempt!.id : null;
  useEffect(() => {
    if (decisionAttempt === null) return;
    if (ownerLookup.state === "failed" && ownerLookup.attempt !== decisionAttempt) {
      setOwnerLookup({ state: "unknown" });
      return;
    }
    if (ownerLookup.state !== "unknown") return;
    setOwnerLookup({ state: "reading" });
    client.listAccounts().then(
      (listed) => {
        const found = listed.find((a) => a.owner);
        setOwnerLookup(found ? { state: "known", id: found.id } : { state: "failed", attempt: decisionAttempt, error: { code: "internal", message: "the accounts list names no owner account" } });
      },
      (e: unknown) => setOwnerLookup({ state: "failed", attempt: decisionAttempt, error: shown(e) }),
    );
  }, [client, decisionAttempt, ownerLookup]);
  const viewer = browser ? account?.id : ownerLookup.state === "known" ? ownerLookup.id : undefined;
  const isActor = decision !== null && !!viewer && viewer === decision.actor;
  const decide = (task: Task, attempt: string, choice: "allow" | "deny") => {
    if (deciding !== "") return;
    setDeciding(choice);
    void run(
      async () => {
        replace(await client.decide(attempt, choice));
        await refresh(task.id);
      },
      task.id,
    ).finally(() => setDeciding(""));
  };
  const cancellable = selected !== null && (selected.state === "running" || selected.state === "verifying" || selected.attempt?.state === "pending");

  const chooseTheme = (next: Theme) => {
    setTheme(next);
    setThemeShown(next);
  };
  const otherTheme = themes.find((t) => t !== theme) ?? "light";
  const shared: QuickAction[] = [
    { id: "import", label: "Import a repository", run: () => setImporting(true) },
    { id: "theme", label: `Switch to the ${themeNames[otherTheme].toLowerCase()} theme`, run: () => chooseTheme(otherTheme) },
    { id: "motion", label: motionOn ? "Turn motion off" : "Turn motion on", run: () => setMotion(!motionOn) },
  ];
  const actions: QuickAction[] = browser
    ? [{ id: "account", label: "Your account and sessions", run: () => setAccountOpen(true) }, ...shared]
    : editor
      ? [{ id: "new-task", label: "Create a task", run: () => newTask() }, ...shared]
      : [
          { id: "import-roots", label: "Manage import roots", run: () => setRootsOpen(true) },
          { id: "new-task", label: "Create a task", run: () => newTask() },
          { id: "accounts", label: "Manage accounts and sessions", run: () => setAccounts(true) },
          { id: "listener", label: "Set up network access", run: () => setListener(true) },
          ...shared,
        ];
  if (ownerBrowser) actions.splice(1, 0, { id: "new-task", label: "Create a task", run: () => newTask() });
  const projectNames = { ...Object.fromEntries(projects.map((p) => [p.id, p.name])), ...names };
  // Leave signs this browser out and stops nothing; a session already gone is signed out too.
  const leaving = useRef(false);
  const leave = () => {
    if (leaving.current) return;
    leaving.current = true;
    void run(async () => {
      try {
        await client.logout();
      } catch (e) {
        if (!signedOut(e)) throw e;
      }
      onLeave?.();
    }, undefined, "leave").finally(() => {
      leaving.current = false;
    });
  };
  const accountSignedOut = useCallback(() => onLeave?.(), [onLeave]);
  // The attempt's own policy, from adad; until the first read after a start, what this window sent.
  const fromAttempt = selected?.attempt?.backend ? selected.attempt : undefined;
  const used = fromAttempt ? { backend: fromAttempt.backend!, model: fromAttempt.model ?? "", effort: fromAttempt.effort ?? "", mode: fromAttempt.mode ?? "" } : attemptId ? ranWith[attemptId] : undefined;

  return (
    <div
      className="ada"
      style={{ "--tasks-width": `${width}px`, "--work-width": `${work}px`, "--tasks-min": `${navWidth.min}px`, "--work-min": `${workWidth.min}px` } as CSSProperties}
    >
      <div className="tasks-pane">
        <Nav
          tasks={tasks}
          loaded={loaded}
          tasksError={tasksError}
          names={projectNames}
          projects={projects.map((p) => p.id)}
          projectsRead={projectsRead}
          browser={browser}
          editor={editor}
          canCreate={owner}
          selectedId={selectedId}
          onSelect={select}
          onRoots={() => setRootsOpen(true)}
          onImport={() => setImporting(true)}
          onNewTask={newTask}
          onAccounts={() => setAccounts(true)}
          onListener={() => setListener(true)}
          onAccount={() => setAccountOpen(true)}
          onProjectSettings={browser || editor ? undefined : setSettingsOf}
        />
        <ResizeHandle
          side="e"
          size={{ width, height: 0 }}
          min={{ width: navWidth.min, height: 0 }}
          max={{ width: navWidth.max, height: 0 }}
          onResize={(size) => setWidth(size.width)}
          label="Resize the task list"
          controls="task-list"
        />
      </div>

      <main className="detail" aria-label="Selected task">
        <NoticeBanner notices={notices} />
        {error && <ErrorLine error={error} />}
        {stopAsk && !stopResult && (
          <StopAsk counts={stopAsk.counts} changed={stopAsk.changed} quits={!browser} busy={pressed === "stop"} onConfirm={confirmStop} onCancel={() => setStopAsk(null)} />
        )}
        {selected ? (
          <>
            <header className="task-head">
              <h2>{selected.objective}</h2>
              <p>
                <span className={`state state-${selected.state}`}>{selected.state}</span> revision {selected.revision}
                {attemptId && (
                  <>
                    {" "}
                    attempt <code>{attemptId}</code>
                  </>
                )}
              </p>
              {selected.attempt?.queue_position !== undefined && <p>Queue position {selected.attempt.queue_position}</p>}
              {selected.criteria && <p className="criteria">{selected.criteria}</p>}
              {selected.provider_configuration && selected.provider_configuration.count > 0 && (
                <p className="note note-warn">
                  The worktree holds provider configuration or hooks the CLI loads:{" "}
                  {selected.provider_configuration.paths.map((p, i) => (
                    <span key={p}>
                      {i > 0 && ", "}
                      <PathText path={p} />
                    </span>
                  ))}
                  {selected.provider_configuration.count > selected.provider_configuration.paths.length && ` and ${selected.provider_configuration.count - selected.provider_configuration.paths.length} more`}.
                </p>
              )}
            </header>
            <div className="actions">
              <BusyButton busy={pressed === "ready"} disabled={selected.state !== "draft"} onClick={() => void run(async () => replace(await client.ready(selected.id, selected.revision)), selected.id, "ready")}>
                Ready
              </BusyButton>
              {owner && (
                <BusyButton
                  busy={pressed === "start"}
                  disabled={selected.state !== "ready"}
                  onClick={() =>
                    void run(
                      async () => {
                        const result = await client.start(selected.id, selected.revision, policy);
                        const { attempt_id, ...task } = result;
                        started(task, attempt_id, policy);
                      },
                      selected.id,
                      "start",
                    )
                  }
                >
                  Start
                </BusyButton>
              )}
              <BusyButton busy={pressed === "cancel"} className="quiet" disabled={!cancellable} onClick={() => cancel(selected)}>
                Cancel
              </BusyButton>
            </div>
            {decision && selected.attempt && (
              <DecisionPanel decision={decision} canAllow={isActor && owner} canDeny={owner} lookupError={!browser && ownerLookup.state === "failed" ? ownerLookup.error : null} onRetry={() => setOwnerLookup({ state: "unknown" })} identityKnown={browser ? viewer !== undefined : ownerLookup.state === "known"} busy={deciding} onDecide={(choice) => decide(selected, selected.attempt!.id, choice)} />
            )}
            {owner && (selected.state === "draft" || selected.state === "ready") && (
              <PolicyPicker matrix={matrix} value={policy} onChange={(next) => setNextPolicy((current) => ({ ...current, [selected.id]: next }))} legend="Start with" />
            )}
            {reviewStates.has(selected.state) && selected.attempt && (
              <Review key={`${selected.id}:${selected.attempt.id}`} client={client} task={selected} matrix={matrix} reviewed={reviewed} onTask={replace} onStarted={started} />
            )}
            <Usage task={selected} />
            <Activity events={events} stream={stream} hasAttempt={Boolean(attemptId)} />
          </>
        ) : importing ? (
          <p className="empty">Importing a repository.</p>
        ) : browser && !ownerBrowser ? (
          <div className="start">
            <h2>Your projects</h2>
            <p className="empty">Select a task to see it here. Creating and starting tasks is not available in the browser yet: use the Ada desktop app.</p>
          </div>
        ) : (
          <div className="start">
            <h2>New task</h2>
            <p className="empty">{browser ? "Choose a project to take a snapshot and create a task." : "Import a repository to give a task its own workspace, or add a task to a project here."}</p>
            {ownerBrowser ? (
              <SnapshotTask key={`${formProject}:${formOpened}`} client={client} projects={projects} matrix={matrix} defaultProject={formProject} busy={pressed === "create"} onCreate={(input, chosen) => void run(() => created(input, chosen), undefined, "create")} />
            ) : (
              <TaskForm key={`${formProject}:${formOpened}`} matrix={matrix} defaultProject={formProject} busy={pressed === "create"} autoFocus={formOpened > 0} onCreate={(input, chosen) => void run(() => created(input, chosen), undefined, "create")} />
            )}
          </div>
        )}
      </main>

      <div className="work-pane">
        <ResizeHandle
          side="w"
          size={{ width: work, height: 0 }}
          min={{ width: workWidth.min, height: 0 }}
          max={{ width: workWidth.max, height: 0 }}
          onResize={(size) => setWork(size.width)}
          label="Resize the work area"
          controls="work-area"
        />
        <WorkArea client={client} task={selected} onChanges={setReviewed} experience={!browser} />
      </div>

      <footer className="status">
        <span className="status-item">
          <span className="status-key">Branch</span> <code>{selected?.snapshot ? `ada/${selected.id}` : "none"}</code>
        </span>
        <span className="status-item">
          <span className="status-key">Executor</span> local
        </span>
        <span className="status-item">
          <span className="status-key">Agent</span> {used ? `${used.backend}, ${used.model || "default model"}, ${used.effort ? `${used.effort} effort, ` : ""}${used.mode}` : selected?.attempt ? "not recorded" : "none"}
        </span>
        <span className="status-item">
          <span className="status-key">Task</span> {selected ? selected.state : "none selected"}
        </span>
        <button type="button" className="stop" disabled={!cancellable} onClick={() => selected && cancel(selected)}>
          Stop
        </button>
        <span className="status-fill">{tasks.length} tasks</span>
        <span className="hint">
          <kbd>Ctrl</kbd> <kbd>P</kbd> commands
        </span>
        <label className="theme-switch">
          Theme
          <select value={theme} onChange={(e) => chooseTheme(e.target.value as Theme)}>
            {themes.map((t) => (
              <option key={t} value={t}>
                {themeNames[t]}
              </option>
            ))}
          </select>
        </label>
        {stopResult && (
          <p role="status">
            {stopResult.reason}: {stopResult.running} running cancellation requested, {stopResult.queued} queued canceled. {browser ? "Ada stops once the work has; this page then loses its connection." : "Waiting for the coordinator to exit."}
          </p>
        )}
        {browser ? (
          <span className="status-item">
            {account && (
              <>
                <span className="status-key">Signed in as</span> <Marked text={account.name} />{" "}
              </>
            )}
            <BusyButton busy={pressed === "leave"} disabled={pressed === "leave"} className="quit" aria-describedby="leave-note" onClick={leave}>
              Leave
            </BusyButton>{" "}
            <span id="leave-note" className="hint">
              Signs this browser out; your tasks keep running.
            </span>
            {ownerBrowser && (
              <>
                {" "}
                <BusyButton busy={pressed === "stop-read"} className="quit" disabled={stopResult !== null || stopAsk !== null} onClick={quit}>
                  Stop Ada's work
                </BusyButton>
              </>
            )}
          </span>
        ) : editor ? null : (
          <BusyButton busy={pressed === "stop-read"} className="quit" disabled={stopResult !== null} onClick={quit}>
            Quit Ada and stop work
          </BusyButton>
        )}
      </footer>
      {rootsOpen && !browser && !editor && <ImportRoots client={client} onClose={() => setRootsOpen(false)} />}
      {importing && browser && <RootChooser client={client} onClose={() => setImporting(false)} onImport={(project) => {
        setNames(current => ({ ...current, [project.id]: project.name }));
        readProjects();
        setImporting(false);
        if (ownerBrowser) newTask(project.id);
      }} />}
      {importing && !browser && (
        <ImportFlow
          client={client}
          matrix={matrix}
          onClose={() => setImporting(false)}
          onProject={(id, name) => {
            setNames((current) => ({ ...current, [id]: name }));
            readProjects();
          }}
          onCreated={async (input, chosen) => {
            await created(input, chosen);
            setImporting(false);
          }}
        />
      )}
      {accounts && !editor && <Accounts client={client} onClose={() => setAccounts(false)} />}
      {listener && !editor && <Listener client={client} onClose={() => setListener(false)} />}
      {settingsOf !== null && projects.some((p) => p.id === settingsOf) && (
        <ProjectSettings client={client} project={projects.find((p) => p.id === settingsOf)!} onClose={() => setSettingsOf(null)} onChanged={readProjects} />
      )}
      {accountOpen && account && <AccountPage client={client} account={account} onClose={() => setAccountOpen(false)} onSignedOut={accountSignedOut} />}
      <CommandPalette client={client} actions={actions} onSelectTask={selectTask} />
    </div>
  );
}
