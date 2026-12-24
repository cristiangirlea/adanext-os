# Changelog

What changed in AdaNext OS, newest first, in the
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format with groups by milestone. Lines
go under Unreleased (see `AGENTS.md`); a release moves them into its own section. The
plan and the reasons behind each change are in `docs/plan.md` and the decisions log of
`docs/implementation-status.md`.

## [Unreleased]

### M4e Editor integration, JetBrains

- The plan for the JetBrains plugin, in five slices: a Kotlin client of `adad`, held to the shared
  Node client by one contract file both clients' tests run, then the plugin, the Ada tool window,
  project actions and a task's changes in the IDE's diff view. It offers what the VS Code
  extension offers and no more, runs only on the user's own machine, and is built as a local
  plugin `.zip`, not published (#217).
- The Kotlin client of `adad` the JetBrains plugin will use, with no IDE dependency yet. It finds
  and reaches the same `adad` as the other clients, over its local pipe or socket only, and proves
  the endpoint before sending anything. It covers calls, the event stream and the editor's
  methods, with the Node client's limits and error codes. One shared contract file now holds the
  editor's calls and their exact requests, and both clients' tests run it (#219).
- A local JetBrains plugin, built as a `.zip` and not published. It connects to the running `adad`
  or starts the one the IDE-wide "Ada coordinator path" setting names (or `ADANEXT_ADAD` when the
  setting is empty; an absolute path either way, never one from a project), leaves it running when
  the IDE closes, and shows its state in the status bar, where a click retries a failed connection
  or opens the setting. In remote development neither the backend nor the thin client contacts or
  starts `adad`, and the status bar says Ada is local only (#222).
- An "Ada" tool window shows the workspace in the IDE's embedded browser, with no network of its
  own: every call goes through the plugin's allowlist to `adad`. It has none of the owner's or the
  desktop's controls, and in a project the IDE does not trust it refuses imports, starts, refines
  and allowing decisions. On Ubuntu 24.04 the IDE may suspend its browser and offers a button to
  enable it (#271).
- Start, cancel and follow tasks from the IDE's Tools menu, with readonly offered first and yolo
  asked for twice. The status bar shows the followed task, and the import takes a folder only from
  a popup of the project's own content roots (#272).
- "Show a task's changes" opens them in the IDE's own diff view, both sides read-only and read
  from Ada's clone, never from the checkout. A file too large to read, a binary file, a symbolic
  link, a submodule and a name that is not UTF-8 are named and not opened (#273).

### M4c Editor integration

- The plan for editor integration, VS Code first: five slices, starting before M4's Ubuntu
  demonstration. The editor is one more local client of `adad` that offers the workspace, task
  starts and decisions, while stopping `adad` and the owner's settings stay in the desktop (#194).
- The desktop and the coming editor extension share one Node client of `adad`. The desktop now
  refuses a relative `ADANEXT_ADAD` at startup with an error dialog, instead of looking it up on
  PATH or in the working directory; unset, it still starts the `adad` beside the app (#197).
- A VS Code extension, packed as a `.vsix` and not published: it connects to the running `adad`
  or starts the one the user's own `adanext.coordinatorPath` setting names (an absolute path,
  never one from a workspace's settings), leaves it running when VS Code closes, and shows its
  state in the status bar. In Restricted Mode it shows tasks but refuses import and start (#200).
- "Ada: Open" shows the workspace in a VS Code panel, with no token and no network of its own:
  every call goes through the extension's allowlist to `adad`. The panel needs no sign-in and has
  none of the owner's or desktop's controls (accounts, network access, project settings, import
  roots, stopping Ada), and in Restricted Mode it refuses import, starts, refines and a decision
  that allows a waiting start (#202).
- The panel imports one of the workspace's own local folders, picked in VS Code; the page never
  sends a path. The command palette starts a ready task (readonly first and preselected, yolo only
  after a second confirmation), cancels one and follows one, and the status bar shows the state of
  the task last started, cancelled, followed or opened in the panel, and opens the panel (#205).
- "Ada: Show a task's changes" opens a task's changes in VS Code's own multi-file diff view: an
  edit, a rename, an added or a deleted file, each side read from Ada's clone through `adad` on a
  read-only file system, never from the checkout. A binary file, one over the 1 MiB read limit, a
  link, a submodule and a name that is not UTF-8 are named rather than opened (#207).

### M4b Web access

- Certificates from Let's Encrypt: `adad` issues and renews the listener's certificate through
  the DNS-01 challenge, with a DNS token file the owner chooses on the desktop. Challenge records
  are cleaned up even after a crash, and a failed renewal is shown to the owner on the desktop and
  in the browser, whose background reads never extend an idle session (#181).
- A page left open in the browser now signs out after 8 idle hours while a task runs too; before,
  its reads of the running task kept it signed in. The task keeps running (#269).

### M4 The workflow

- A task shows its attempts and what each used: model tokens, input, output and cost, taken from
  the engine's final result and marked reported, estimated or unknown. A missing number is never
  shown as zero, and a task's total appears only when every attempt has the value and its own
  engine run. The task list can show all tasks, the active ones or past ones, with counts (#243).

### Fixes and hardening

- A task chosen in the command palette opens even when the workspace has not read it yet, for
  example one another window just created (#182).
- A check runs only in the working directory that was checked: a directory renamed or replaced
  before the check runs is never used (#184).
- An attempt that may change files tells the agent that Ada runs the checks and commits its
  changes, so the agent no longer spends its turns on commits and check runs that auto mode
  refuses. A readonly attempt's prompt is unchanged (#190).
- An accepted task keeps its changes in view: accept, refine, start and the other task changes
  answer with the task as a read gives it, attempt included. The checks warning says its piece
  once, a project's New and Settings links are apart, the review and activity fit a narrow middle
  column, and an experience card that cannot be read draws nothing (#191).
- The review and the activity keep a readable width in a window narrower than 1100px, as a
  1280px screen at 125% gives: the task list and the work area give way first, down to their
  resize minimums, and a resize handle moves from the width its pane is shown at (#211).
- The desktop, VS Code and JetBrains now allow up to five seconds by default to check for a
  running coordinator. They distinguish a handshake timeout from an invalid proof and never
  start a second coordinator after a handshake timeout (#231).
- The desktop and VS Code refuse to read a task file if its path contains malformed Unicode.
  The VS Code panel now reports the error instead of leaving the request pending (#248).
- A check that ends or times out quickly keeps the output it printed: Ada reads what is left in
  its pipe before closing it, for at most the grace period and only until a stop. A log cut short
  that way is marked incomplete, and the check view's note says so (#249).
- When the JetBrains plugin cannot connect to `adad`, it keeps the message in the tooltip and
  logs the exception and its causes in `idea.log`. If an IDE test times out waiting for a status,
  it reports the expected status and the widget's tooltip when safe to display (#253).
- The JetBrains status bar no longer stays at "Ada: Checking" when `adad` answers while the IDE is
  still opening the project (#270).
- If SQLite cannot take the write lock in time, any request that needs it returns `503 busy` with
  `Retry-After` instead of an internal error: a change, a sign-in or sign-out, or a read that
  refreshes its session. Nothing was saved, so send it again; for a change, use the same request
  body and `Idempotency-Key`, so that it is never made twice. A passkey sign-in starts over
  (#254, #278).
- VS Code and the JetBrains plugin no longer show files from an attempt that a refine has replaced.
  If a refine ends while a task's changes are being read, no file opens and each is named with "the
  task has newer changes", also when the refine removed the file or the file is a deleted one.
  VS Code checks a deleted file again when it reads an earlier diff anew, as after a restart
  (#281, #282).
- The JetBrains plugin notices when `adad` stops: the status bar says "Ada: Disconnected" and an open
  page gets a "Try again". It starts `adad` again only when asked, with a click there or an action in
  the Ada menu, so "Quit Ada and stop work" holds. It used to say "Connected" until the IDE restarted
  (#284).
- When the Ada page in VS Code reloads, it no longer takes a late answer meant for the page before it.
  Each answer now names its page, as in the JetBrains plugin, and the new page drops one that names
  another (#286).
- If the repository changes while Ada takes a snapshot, for example because an IDE saves one of its own
  files, Ada starts the snapshot over once by itself. It asks you to try again only if the repository
  changes a second time, or if the first try took 10 seconds or more (#288).

## [0.1.0] - 2026-12-01

A developer preview: the first tagged version, built and run from source (`README.md`,
Building). There is no installer or package yet (M9), and agents run locally only (the
virtual machine is M5).

### M4b Web access

- Import roots: the owner grants folders on the coordinator to named accounts. A granted account
  browses, inspects and imports a repository below one from the browser, and never sends or
  sees a host path. A git-URL import is refused everywhere. A snapshot over the network can take
  untracked files (#168).
- Permission decisions: each project has a default mode (`readonly` until the owner raises it).
  A start above it waits for its starter's Allow, and only the launch claim starts an attempt.
  Membership is managed from the desktop. The stop shows other users' work and asks before
  anything stops. The owner account can create, start and decide tasks from the browser (#165).
- The browser UI: sign-in with a passkey or a password, enrollment with a code, the account's
  sessions and credentials, and "Leave". Both shells list projects, including those with no task
  yet. A session that ends or changes reloads the page (#162).
- The TLS listener, from files. It is off by default and set from the desktop, with a checked
  certificate and key, never plain HTTP. Every request needs the configured host. A change needs
  the exact origin and a JSON body. Each route the network does not serve is refused, with its
  reason (#159).
- Accounts, credentials and sessions: passkeys, an optional Argon2id password, enrollment codes,
  throttled sign-in, and session revocation that closes open streams (#155).
- The execution boundary: the owner chose a separate OS account per user, and the first probes
  are recorded (#157). M4b is planned in nine slices (#153).

### M4 The workflow

- Scan the agent's changes for secrets, and answer each finding at accept (#132).
- An experience card from the pinned engine's stats (#129).
- An opt-in live demonstration of the whole workflow through the app (#125, #126).
- The workspace UI: navigation, readable activity, changes, checks, files, the import flow and
  review (#123).
- A task's own changes and files. Findings and accept are bound to what was reviewed. Refine runs
  as a fresh attempt on the task's branch (#122).
- The UI foundation: light and workshop themes set before the first paint, a contrast check, a
  motion switch, the Ctrl+P palette and a resizable layout (#121).
- A task's declared checks run in fresh worktrees at Ada's commit of the agent's result, against
  a baseline (#115).
- The real engine: the pinned `hrn` built reproducibly and checked by an embedded hash. Starts are
  checked against an honest capability matrix, and provider configuration is reported (#113,
  #116).

### M3 Reading a repository

- Drift against the newest snapshot. A launch rechecks the snapshot and the worktree's manifest
  (#100).
- Each task runs in its own worktree of Ada's clone, with its snapshot committed (#97).
- Import a repository and snapshot its staged, unstaged and chosen untracked work, without
  touching the user's checkout (#85).
- Inspect a repository through a mirror git directory, so nothing the repository configures runs
  (#81).

### M2 The coordinator

- The window can close: the desktop finds or starts `adad`, and "Quit Ada and stop work" stops
  work (#76).
- The queue: attempts launch one at a time across users. A fourth queued start is refused, a
  queued task can be cancelled, and the owner can stop everything with a reason (#70).
- The React UI behind `AdaClient`, the Electron shell with its preload bridge, and the event
  stream client (#68).
- Artifacts are referenced by the store, and readable through the attempt that stored them (#66,
  #150).
- The local executor: the pinned engine per attempt, ordered events, cancel, and recovery after
  a crash (#40).
- Content-addressed artifacts, written before anything references them (#35).
- The `/v1` API over a per-user pipe or socket, with server-sent events and bounded streams (#31,
  #47).
- A per-user named pipe or owner-only socket, and a single coordinator per user (#28).
- Durable state in SQLite, with users, membership and actors (#18).

### Fixes and hardening

- Serve the shared UI's files with fixed content types, whatever the machine's file associations
  (#170).
- `adad`'s child processes start without a console window on Windows (#146).
- A check worktree is removed through open directories, so a link swapped in meanwhile is not
  followed. A refused removal is recorded in the attempt's activity (#134, #142, #144).
- The Windows process broker gets its own time limit (#137). The desktop waits for `adad`'s
  launcher before counting its start-up wait (#87, #149).
- The engine gets only the environment the real CLIs need, never an API key or token, and the
  preparing deadline is a flag (#106).
- The executor: a forced kill reaches the whole process tree, output after exit and the start
  request (its model name and lengths) are bounded, and cancels race correctly with a launch
  (#59, #107, #111).
- Window, IPC and API follow-ups: handles, accept retries, starts during a stop, and detach edge
  cases (#96, #101).
- Backups are atomic and never replace an existing file. Sweeps touch only their own staging, and
  unreferenced artifacts are removed (#43, #52, #82).
- Artifacts: content-checked reuse and repair, no symlinks, private directories, and a sweep of
  stale files (#49, #51).
- IPC: the Windows pipe library is pinned so closing the listener cannot hang, and the reviews'
  hardening is applied (#38, #45, #55). The API follow-ups are applied (#56).
- The database and its backups are private to the user on Unix (#24).

### Project

- Bootstrapped as a public MIT repository with `AGENTS.md`, and CI on GitHub's runners (#1, #12,
  #13, #14).

[Unreleased]: https://github.com/cristiangirlea/adanext-os/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/cristiangirlea/adanext-os/releases/tag/v0.1.0
