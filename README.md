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

Use Git, Go 1.26.4 and Node 22.16.0, from the repository root in Git Bash on Windows 11 or Bash in
an Ubuntu 24.04 desktop session. Ada runs the Harness engine at the revision pinned in
[`engine/engine.json`](engine/engine.json): give the build script a clean Harness checkout at that
revision. It builds `hrn` into `.engine/` and refuses a binary whose hash differs from the pin.

```bash
bash scripts/build-engine.sh /path/to/pinned-harness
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

`ADANEXT_ADAD` must be an absolute path; the desktop refuses a relative one. The desktop connects
to the running coordinator (`adad`) or starts that one. Closing the window stops nothing: `adad`
keeps the work going. To stop it, use **Ada** > **Quit Ada and stop work**, which shows what a stop
would end and asks first.

## Run and review a task

1. Select **Import a repository**, then **Choose a folder**, and pick a local Git repository. Read
   the inspection's findings and resolve any blockers, then select **Import and take the
   snapshot**. Ada never changes your checkout; it works in its own clone. For a project you
   already imported, use **New task** instead.
2. In the task form, enter the **Objective** and **Acceptance criteria**. Under **Agent**, choose
   the **Backend** (`claude` or `codex`, the CLI signed in with your own plan), then the mode, and
   a **Time limit** and **Turn limit** where the backend offers them. `readonly` is the default;
   each mode shows what it holds for that backend.
3. Under **Checks**, use **Add a check** for a command that runs in this project, without a shell
   (for example `node --test sum.test.js`). Select **Create**, then **Ready** and **Start**. A mode
   above the project's default waits for your decision: read the backend and mode it would run
   with, then choose **Allow** or **Deny**.
4. Follow the task until it reaches `awaiting_review`. In the **Checks** tab, each result shows
   the baseline beside it, so an old failure reads apart from a new one. In **Changes**, read the
   files and the diff; **Accept** is enabled once you have, and once each possible secret it found
   is answered. Use **Add the finding** to note what is wrong, and **Refine** to start a new attempt
   with the findings. **Accept** records the reviewed commit with its check results in Ada;
   integration back into your repository is a later milestone (M7).

## What has been demonstrated

The [Windows desktop record](docs/evidence/m4.5-windows/results.json) from December 1 is a real
run on a Claude plan through `bash scripts/live-demo.sh`: mode `auto`, a five-minute time limit
and a five-turn limit. The check failed on the baseline and passed with exit code 0 on the
changed revision, and the reviewer accepted the change to `sum.js`. Its
[eight screenshots](docs/evidence/m4.5-windows) cover import through acceptance. The Ubuntu
demonstration is still open under #124. For the automated tests, with a real window and a test
engine, run `bash scripts/check.sh` from the repository root.

## Status

Milestones M1 (in the Harness repository) to M3 are merged, and so is the code of M4. M4 stays
in progress until its demonstrations are recorded (#124). M0 waits on one owner action: which
machine details and local paths leave the docs.

The browser interface (M4b) connects to a coordinator configured for network access; browser
import chooses from the coordinator's configured import roots. Its evidence from a second computer
is still pending. The VS Code extension (M4c) is verified, the JetBrains plugin (M4e) is being
built, and resume intelligence (M6) has started with the Recent work preview. Agents run locally
only: VMware execution (M5), integration (M7) and installer packages (M9) are planned milestones.

Ada starts the pinned engine as `hrn exec --protocol v1`, never whichever `hrn` is on your PATH;
use the verified binary in `.engine/`.

- [`docs/plan.md`](docs/plan.md): the accepted plan.
- [`docs/implementation-status.md`](docs/implementation-status.md): what is done, with evidence,
  and the decisions log.
- [`docs/backlog.md`](docs/backlog.md): the slices, in order.
- [`CHANGELOG.md`](CHANGELOG.md): what changed in each release.

## Building and testing

```bash
bash scripts/check.sh
```

It runs everything CI runs. Agents and contributors: read [`AGENTS.md`](AGENTS.md) first.
