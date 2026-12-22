# AdaNext OS

A workspace (an installed desktop application, a web interface served to the owner's own network
and, later, a bootable system) that remembers a project's state, proposes the next bounded task,
runs the chosen agent on a feature branch, and brings back verified changes for review. The
accepted plan is `docs/plan.md`, amended in the decisions log of `docs/implementation-status.md`,
which also holds progress and evidence; the work queue is `docs/backlog.md`. Read all three before
taking a slice, and don't reopen a recorded decision.

## Layout

| Path | Holds |
|---|---|
| `internal/engine/` | The pinned Harness engine: its source revision, the identity of a built binary, and the capability matrix starts are checked against. |
| `internal/artifact/` | Durable content-addressed artifacts and their filesystem boundary. |
| `internal/executor/` | Local supervision of the pinned engine and attempt event ingestion. |
| `cmd/adad/` | The coordinator process and its lifecycle. |
| `cmd/ada-live/` | The opt-in live harness (`ADANEXT_LIVE=1`, never in CI): real readonly runs on the owner's plans. |
| `internal/api/` | Versioned HTTP API and event subscriptions. |
| `internal/store/` | SQLite state, schema migrations, and task records. |
| `internal/ipc/` | Private local listener and singleton lock. |
| `internal/nowindow/` | Marks a command to start without a console window (`nowindow.Set`): adad runs detached on Windows, so every command it starts sets `CREATE_NO_WINDOW` (a test scans `internal/` and `cmd/adad` for it). |
| `internal/source/` | Reading a user's repository: the git runner, the layout, config and index read in Go, the mirror git directory, inspection with its blockers and findings (provider configuration among them), the capture a snapshot takes, and Ada's clone of each project with the attempts' worktrees and their manifests, a task's changes and files read through git, the secret scan of a change set, and a worktree's removal. |
| `engine/engine.json` | The Harness revision Ada runs and its build's SHA-256 per platform, embedded into `adad` by `engine/pin.go`. Change it only in a slice that says why. |
| `ui/` | The React and TypeScript app the desktop, the browser and the editor's webview load. It reaches `adad` only through `AdaClient` (`ui/src/client/api.ts`); the adapters under `ui/src/client/adapters/` are the only modules that may touch the bridge, the editor's webview host or the network. |
| `client-node/` | The Node client both shells share (private, built from source): `adad`'s lifecycle and endpoint, the SSE client, and the dispatcher that checks a call against the shell's allowlist and forwards it as its /v1 request. |
| `vscode/` | The VS Code extension, a local client of `adad` (M4c): it connects to the running one or starts the binary the user's `adanext.coordinatorPath` names, and carries the shared client and the built UI, which "Ada: Open" shows in a webview on the `"editor"` channel with no network of its own. The panel imports one of the workspace's own folders, picked in VS Code; the palette starts (readonly first), cancels and follows tasks, and opens a task's changes in VS Code's diff view from a read-only file system that reads Ada's clone through `adad`; the status bar shows the followed task. `scripts/check.sh` packs a `.vsix`, never publishes it, and `scripts/test-vscode.sh` runs it in VS Code's test host against a real `adad` and the fake engine. |
| `desktop/` | The Electron shell: main (the bridge, which checks the sender and hands calls to the shared dispatcher, and the native dialogs) and preload (over the UI's `bridgeApi`). Versions are pinned. End-to-end tests in `desktop/e2e/` run the real window against a real `adad` and the fake engine. |
| `jetbrains/` | The pinned Gradle build and the Kotlin client of `adad` for the JetBrains plugin (M4e), covering location, endpoint and handshake, launch (`findOrStart`), calls, the event stream and the editor's dispatcher. |
| `jetbrains/plugin/` | The local IDE plugin (M4e.2): application-level coordinator settings, project startup, the status widget and the "Ada" tool window (M4e.3), which serves the built `ui/dist` in the IDE's embedded browser and refuses every other load, and the project actions under Tools, Ada (M4e.4): start, cancel and follow a task, import a content root through a popup, and the followed task in the status bar, and a task's changes in the IDE's diff view (M4e.5), read through `adad`. The build needs `ui` built first; it packs and inspects a plugin ZIP, verifies it against the pinned IDE, and tests it in that IDE with Starter and Driver. |
| `clients/` | The shared editor contract file run by the Node and Kotlin clients' tests. |
| `scripts/check.sh` | Everything CI runs, in order. |
| `scripts/live-demo.sh` | The opt-in live demonstration through the app (`ADANEXT_LIVE=1`, never in CI): `desktop/e2e/live/`. |
| `scripts/test-hooks.sh` | Tests for the two Claude hooks, run by `check.sh`. |
| `scripts/gen-settings.py` | Writes `.claude/settings.json`, giving every Bash rule its PowerShell twin. Edit the lists there, not the JSON. |
| `scripts/build-engine.sh` | Builds `hrn` from a clean Harness checkout at the pinned revision into `.engine/`. |
| `docs/` | Plan, status and backlog. |
| `CHANGELOG.md` | What changed, by milestone, each line with its pull request. |

Planned, not yet present: `cmd/ada-guest` (M5).

## Build and test

Go as pinned in `go.mod`; Node as pinned in `desktop/.nvmrc`. The JetBrains client requires
Temurin JDK 21 (21.0.13.1+2, as pinned in `.github/workflows/ci.yml`). CI runs `bash scripts/check.sh`;
run the same before a pull request (`/check` does):

```bash
bash scripts/check.sh
```

It runs `go vet`, `go build`, `go test -count=1`, `go test -race` where cgo and a C compiler exist,
the repository rules (`.claude/hooks/repo-rules.sh`: gofmt, the Harness-internal import ban,
Electron isolation), a syntax check of every script, the hook tests, `npm ci --ignore-scripts` in
`client-node/`, `desktop/`, `ui/` and `vscode/`, the UI themes' contrast check (`ui/scripts/contrast.mjs`),
and in each a typecheck and Vitest (`--maxWorkers=2`), then a build in `ui/`, `desktop/` and `vscode/` (in
`ui/`, then a check of the built page, `ui/scripts/check-dist.mjs`; in `vscode/`, a packed `.vsix`
and a check of what it holds), the desktop's end-to-end tests, the extension's host tests, and
`scripts/test-jetbrains.sh` for the Kotlin client tests, plugin `.zip` build and contents check, Plugin Verifier,
and headful IDE tests (under Xvfb on Linux). Its two remote development tests need a JetBrains licence on the machine, so they run only with `ADANEXT_JETBRAINS_REMOTE=1`, never in CI. The owner's Windows PC has no cgo: there, `-race` is left to CI.

The repository is public (since 2026-10-13, MIT), so CI runs on GitHub's runners, free for public
repositories: pull requests on `ubuntu-latest`, pushes to `main` on `ubuntu-latest` and
`windows-latest`. The owner's rule keeps their lab runners for private repositories; never add
one here. Keep `GOFLAGS=-p=4`, and cap Vitest and Playwright workers when they arrive.

## Rules of this repository

- **Harness stays separate.** Ada runs the pinned `hrn` binary through its versioned `exec`
  protocol. Never import `github.com/cristiangirlea/harness/internal/...`, and never use whichever
  `hrn` is on PATH: build it with `scripts/build-engine.sh` and record its hash.
- **No paid model calls in tests.** Tests use fake backends and helper processes. Live model runs
  go through `hrn` on the owner's Claude or Codex plans only, always with `-b claude` or
  `-b codex` named, small and gated; never an API key.
- **Evidence over claims.** An agent saying "done" is not acceptance. Status moves to
  `verified` only with the revision, the commands, and their results in
  `docs/implementation-status.md`. Keep `implemented` and `verified` apart.
- **The plan is preserved.** Record material changes and their reasons in the status file's
  decisions log; don't silently rewrite `docs/plan.md`.
- **Records stay loadable.** Once a SQLite schema ships, changes are forward migrations in a
  transaction; never edit an applied migration.
- **Desktop security.** Context isolation and renderer sandboxing on, Node integration off, IPC
  senders validated, a narrow typed preload bridge, previews in separate sandboxed content with no
  bridge. See `.claude/rules/desktop.md`.
- **The user's checkout is never touched.** Ada never stashes, resets, cleans or commits a
  repository it imports; it works in its own clone.

## Working rules

- One branch per slice (`m<N>/<short-name>`), one pull request, linked to its issue. Work in a
  worktree when the main checkout is busy.
- **Everything is tested before a merge**: `scripts/check.sh`, tests for every behaviour the
  change adds or alters, and CI green on GitHub's runners. Only then may an agent merge its pull
  request, and only through it (`gh pr merge <n> --merge --delete-branch --match-head-commit
  <sha>`), when an independent review ran and its findings are fixed, a security read of the diff
  has nothing open, and the head being merged is the commit all of that ran on. Never `--auto`
  or `--admin`, never push to `main`, never tag or release.
- Delegated work goes through `hrn` with a bounded task packet: base revision, objective,
  acceptance criteria, owned files, exclusions, backend and model, timeout, required tests. One
  writer per worktree. Independent slices may run two at a time from M3 (`docs/plan.md`,
  section 8).
- Commit messages: the area first, lower case, then a plain sentence
  (`engine: refuse a pin whose revision is not a full commit`). No emoji and no AI attribution
  anywhere: no `Co-Authored-By`, `Assisted-by` or "Generated with" in commits, pull requests,
  comments or docs. Use the configured git identity; check `git config user.email` first.
- Tests first, seen failing. Files are LF (`.gitattributes`). Secrets are never read, printed or
  committed. Small diffs; don't restyle what you didn't change.
- **Changelog and releases.** `CHANGELOG.md` follows Keep a Changelog, grouped by milestone (Fixes
  and hardening for a fix to earlier work). A change to what Ada does, or a decision, has its line
  with its PR number under `## [Unreleased]`, added in one Markdown-only changelog PR after the code
  PRs merge (one per batch; CI-, test- and internal-docs-only changes skip it). A release, only when
  a maintainer asks, is a prep PR that moves those lines under `## [X.Y.Z] - YYYY-MM-DD`, leaves
  Unreleased empty, updates the compare links and every place naming the version, and says "Part
  of #N", never a closing keyword; after it merges with CI green, a maintainer tags `vX.Y.Z` on that
  merge commit and the GitHub release notes are that section.
