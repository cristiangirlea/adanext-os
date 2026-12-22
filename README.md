# AdaNext OS

**Problem.** When agents work across repos, the resulting branch, changes, and test evidence are easy to lose across logs and windows.

**Who it’s for.** Developers who want a workspace for steering and reviewing coding-agent work.

**When to use it.** Use the workspace to track tasks and inspect changes and checks before making a decision, instead of piecing that history together from terminal logs.

A workspace that remembers where a project was left, proposes the next bounded task, runs the
chosen coding agent on a feature branch, locally or in a VMware virtual machine, and brings back
verified changes for review. One product in three forms: an installed application for Windows 11
and Ubuntu 24.04, a web interface that the same coordinator serves to browsers on your own network,
and, later, a bootable system. It is distributed from https://adanext.si; nothing runs there.

AdaNext OS v0.1.0 is a developer preview built from source. The Electron desktop imports a Git
project, runs a bounded task in Ada's own clone of it, and lets you review the checks and changes
before accepting a revision.

## Start the desktop

You need Git 2.45.1 or later, Go 1.26.4, Node 22.16.0, and the `claude` or `codex` CLI installed
and signed in with your own plan. Run the commands below from the repository root in Git Bash on
Windows 11, where they have been run as written. On Ubuntu 24.04 the same steps apply in Bash in a
desktop session. The build steps have been run on 24.04 under WSL, but the desktop has not been
demonstrated on Ubuntu yet (#124).

Ubuntu 24.04's own Git reports 2.43.0, which Ada refuses: the desktop starts, but it cannot import
a repository. Install a newer one first, for example from the
[Git stable releases archive](https://launchpad.net/~git-core/+archive/ubuntu/ppa). `adad` checks
Git when it starts, so after an upgrade stop a running one (see below) and start the desktop again.

Ada runs the Harness engine at the revision pinned in [`engine/engine.json`](engine/engine.json).
The build script takes a clean Harness checkout at that revision, builds `hrn` into `.engine/`, and
refuses a binary whose hash differs from the pin.

```bash
revision=$(sed -n 's/.*"revision": *"\([0-9a-f]*\)".*/\1/p' engine/engine.json)
git clone https://github.com/cristiangirlea/harness ../harness-pinned
git -C ../harness-pinned checkout --quiet "$revision"
bash scripts/build-engine.sh ../harness-pinned
suffix=""
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) suffix=".exe";; esac
mkdir -p bin
go build -p=4 -o "bin/adad$suffix" ./cmd/adad
(cd ui && npm ci --ignore-scripts && npm run build)
(cd desktop && npm ci --ignore-scripts && node node_modules/electron/install.js && npm run build)
export ADANEXT_ADAD="$PWD/bin/adad$suffix"
export ADANEXT_ENGINE="$PWD/.engine/hrn$suffix"
if [ -n "$suffix" ]; then
  export ADANEXT_ADAD="$(cygpath -m "$ADANEXT_ADAD")"
  export ADANEXT_ENGINE="$(cygpath -m "$ADANEXT_ENGINE")"
fi
(cd desktop && npm start)
```

`ADANEXT_ADAD` must be an absolute path; the desktop refuses a relative one. The desktop starts
that coordinator (`adad`) with that engine, unless an `adad` is already running: then it connects
to the running one, and the engine it was started with stays. Closing the window stops nothing:
`adad` keeps the work going. To stop it, use **Ada** > **Quit Ada and stop work**, which shows what
a stop would end and asks first. If a start says the engine is unavailable, the running `adad` has
none: stop it that way and start the desktop again with the variables above.

## Run and review a task

1. Select **Import a repository**, then **Choose a folder**, and pick a local Git repository. Read
   the inspection's findings and resolve any blockers, then select **Import and take the
   snapshot**. Ada never changes your checkout; it works in its own clone. Each task starts from
   a snapshot, so for a new task in a project you already imported, import the same folder
   again: Ada says it is already imported, and the new task joins that project with a fresh
   snapshot.
2. In the task form, enter the **Objective** and **Acceptance criteria**. Under **Checks**, use
   **Add a check** for a command that runs in this project, without a shell (for example
   `node --test sum.test.js`).
3. Under **Agent**, choose the **Backend** (`claude` or `codex`), then the mode, and a **Time
   limit** and **Turn limit** where the backend offers them. `readonly` is the default; each mode
   shows what it holds for that backend. Select **Create**, then **Ready** and **Start**. A mode
   above the project's default waits for your decision: read the backend and mode it would run
   with, then choose **Allow** or **Deny**.
4. Follow the task until it reaches `awaiting_review`. In the **Checks** tab, each result shows
   the baseline beside it, so an old failure reads apart from a new one. The **Changes** tab
   shows the changed files and the diff, and **Files** the files of that commit. **Accept** is
   enabled once the Changes tab has loaded the current changes, whose commit it accepts, and each
   possible secret found in them is answered.
5. Use **Add the finding** to note what is wrong. To try again, expand **Refine: a new attempt
   with the findings**, pick the agent, and select **Refine**; a failed or canceled task can be
   refined too.
   **Accept** records the reviewed commit with its check results in Ada: it stays on the task's
   branch `ada/<task id>` in Ada's own clone. Bringing it back into your repository is a later
   milestone (M7).

## What has been demonstrated

The [Windows desktop record](docs/evidence/m4.5-windows/results.json) from December 1 is a real
run on a Claude plan through `bash scripts/live-demo.sh`: mode `auto`, a five-minute time limit
and a five-turn limit. The check failed on the baseline and passed with exit code 0 on the
changed revision, and the run accepted the change to `sum.js`. Its
[eight screenshots](docs/evidence/m4.5-windows) cover the workspace through acceptance. The Ubuntu
demonstration is still open under #124.

## Status

Milestones M1 (in the Harness repository) to M3 are merged, and so is the code of M4. M4 stays
in progress until its demonstrations are recorded (#124). M0 waits on one owner action: which
machine details and local paths leave the docs.

The browser interface (M4b) connects to a coordinator configured for network access; browser
import chooses from the coordinator's configured import roots. Not there yet: tasks that run for
a user other than the owner (M4b.6), and M4b's evidence, from a second computer among others
(M4b.9). The VS Code extension (M4c) and the JetBrains plugin (M4e) are verified; both are built
from source and not published. Resume intelligence (M6) has started with the Recent work preview.
Agents run locally only: VMware execution (M5), integration (M7) and installer packages (M9) are
planned milestones.

Ada starts the pinned engine as `hrn exec --protocol v1`, never whichever `hrn` is on your PATH;
use the verified binary in `.engine/`.

- [`docs/plan.md`](docs/plan.md): the accepted plan.
- [`docs/implementation-status.md`](docs/implementation-status.md): what is done, with evidence,
  and the decisions log.
- [`docs/backlog.md`](docs/backlog.md): the slices, in order.
- [`CHANGELOG.md`](CHANGELOG.md): what changed in each release.

## Building

```bash
bash scripts/check.sh
```

It runs everything CI runs, including the desktop's end-to-end tests with a real window and a
test engine, and the JetBrains plugin's build, which needs Temurin JDK 21. Agents and
contributors: read [`AGENTS.md`](AGENTS.md) first.
