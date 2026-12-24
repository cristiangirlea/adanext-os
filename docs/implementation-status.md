# Implementation status

Updated 2026-12-22. Statuses: not started, in progress, implemented (code merged), verified
(evidence below names the revision, commands and results). The plan is `docs/plan.md`; the slices
are in `docs/backlog.md`.

| Milestone | Status | Where | Next |
|---|---|---|---|
| M0 Baseline | in progress | this repository: #1, #12, #13, #14 merged | Owner action 8 |
| M1 Execution protocol | implemented | Harness issue #49 (closed): #50 to #53, `main` at `8dd2659` | Windows CI leg on Harness `main`, then verified |
| M2 Durable coordinator | implemented | M2.1 to M2.4c merged, the last as #76 (`4ef4e5c`, 2026-10-16); follow-ups #82, #88, #94, #96, #101, #103, #107 and #111 (the last 2026-10-25); M2.1 verified | The open follow-up issues from the M2 reviews |
| M3 Project workspaces | implemented | Slices in `docs/backlog.md` (#78); M3.1 #81, M3.2 #85, M3.3 #97, M3.4 #100; content several owners stored is read through each attempt that stored it, migration 0013 (#89, 2026-11-21) | #83: online-only metadata is read through the cloud filter (tests, 2026-12-04) |
| M4 First local workflow | in progress | Slices in `docs/backlog.md` (#109, #117); M4.1 (#112) verified: #113, live runs in #116; M4.2 (#114, #108) #115; M4.3 (#118) #122, M4.4a (#119) #121, M4.4b (#120) #123 and M4.5's opt-in demonstration (#124) #125, into `main` with #126 (`b36259f`); M4.6 (#130) #132; the experience card (#128) #129; check worktree removal through a linked parent refused, #134 (`aa72d93`, 2026-11-18); adad's children start without a console window on Windows, so a closed console no longer ends a git call (#145, 2026-11-20); the desktop waits for adad's launcher, so a cold Windows PowerShell broker no longer outlasts it (#138, 2026-11-21); M4.7 usage per attempt (#235) #243, verified on `main` at `aa6b87a` (2026-12-20); M4.2 to M4.4b and M4.6 implemented, none of them verified | M4.5's Ubuntu demonstration (#124, open; owner action 13); Windows recorded 2026-12-01. The Windows CI job on `main` passes again at `763a797` (#127: #137 and #139, 2026-11-18). M4 stays in progress until the demonstrations are recorded |
| M4b Web access | in progress | Nine slices in `docs/backlog.md` (decisions log, 2026-11-23); M4b.2 accounts, credentials and sessions merged (#155); M4b.3 the TLS listener from files merged (#159; decisions log, 2026-11-24, M4b.3's listener details); M4b.4 the browser UI merged (#162; decisions log, 2026-11-25, M4b.4's browser shell); M4b.5 membership, permission decisions and the owner's stop merged (#165; decisions log, 2026-11-25, M4b.5: what needs a permission decision); M4b.7 import roots and the chooser merged (#168; decisions log, 2026-11-26, M4b.7: import roots and the race the chooser accepts); M4b.8 certificates through DNS-01 merged (#181; decisions log, 2026-12-01, M4b.8's issuance details); M4b.1's boundary chosen by the owner, an OS account per user (decisions log, 2026-11-24) | M4b.1's account and Linux probes wait for the owner's scratch accounts and a Linux machine (owner action 16); evidence from a second computer (decisions log, 2026-10-13) |
| M4c Editor integration | verified | Five slices in `docs/backlog.md` (decisions log, 2026-12-04, #91); M4c.1 (#195), M4c.2 (#199), M4c.3 (#201), M4c.4 (#204) and M4c.5 (#206) merged, the last as #207; verified on `main` at `1d279e8` (2026-12-07), both CI jobs green once #211 fixed the Windows job, evidence below | M4e, the JetBrains plugin |
| M4d Headless server | not started | `docs/backlog.md` (#147) | After M4b; behind an access proxy first; its own gate (decisions log, 2026-11-23) |
| M4e Editor integration, JetBrains | verified | Five slices in `docs/backlog.md` (decisions log, 2026-12-07, #92); M4e.1 the Kotlin client and its build merged (#219, `644d3c0`, 2026-12-08); M4e.2 the plugin and `adad` merged (#222, `8e1beb4`, 2026-12-11); M4e.3 the tool window merged (#271, `71f8ba5`), M4e.4 the project actions and M4e.5 the diff view (#273) merged with #272 (`ea5476a`, 2026-12-22); verified on `main` at `ea5476a` (2026-12-22), both CI jobs green, evidence below | #264 and #265 for a decision |
| M5 VMware execution | not started | | Packer and VM storage location, see below |
| M6 Resume intelligence | in progress | Recent work preview (#225, part of #131) | The remaining citation checks in `docs/backlog.md` (#133) |
| M7 Review and integration | not started | The export's secret scan in `docs/backlog.md` (#130, decisions log, 2026-11-06) | |
| M8 Recovery and routing | not started | | |
| M9 Packaging and dogfood | not started | | |

## M6 preview scope (#225)

Opening Recent work reads the selected task in its project. It shows the newest attempt
and its check records as of that read. The coordinator marks results against the branch tip.
The preview withholds totals and suggestions if the records are incomplete, stale or disagree.
Expand each record to inspect its ID and outcome. Command arguments stay out of the preview.
Changing tabs closes the preview. If the Checks tab and the latest task read disagree,
the preview withholds its summary. Opening Checks reads results again and can show newer data.
Reopen Recent work to refresh after an external branch change.

The preview reads no earlier attempts (the task API lists them since M4.7), and the API supplies
no check completion times. There is no search
across tasks, saved summary, global run history, model, Ada Markdown integration or continuation
in this slice. Free-text support checks remain open under #131.

## M0 evidence

### Harness baseline (2026-10-11)

Harness `main` at `1ca56193998ca0dd1f56e64ef86c67953771f74a`, in a fresh worktree, on the
owner's Windows 11 Pro PC (build 26200), go1.26.4:

| Check | Result |
|---|---|
| `go vet ./...` | pass |
| `go build ./...` | pass |
| `go test -count=1 ./...` | pass, 12 packages |
| `go test -run='^$' -fuzz=FuzzParseSSE -fuzztime=10s -parallel=4 ./internal/agent` | pass |
| `go test -run='^$' -fuzz=FuzzCodec -fuzztime=10s -parallel=4 ./internal/mcp` | pass |
| `bash -n` on the release and api-check scripts | pass |
| gofmt on tracked files | clean |
| `go test -race` | not run: no cgo on this PC; Harness CI runs it on Linux |
| release dry run | not run locally; Harness CI runs it |

The candidate the plan names, `8d521f0` on `antigravity-cli`, is two unreviewed commits ahead of
`main` and has never been pushed. See the decisions log.

### Engine build (2026-10-11)

`bash scripts/build-engine.sh` against that clean worktree built `.engine/hrn.exe` for
windows/amd64 with go1.26.4 and `-trimpath`. Two builds gave the same SHA-256,
`0d361f6e171ef7c1f861489b20fb2ecd1a3e5111cf080e2847aadb442b6fc8bb`. The script refused a checkout
at another revision. Go embedded no VCS revision in these builds, so the script's own revision and
cleanliness checks plus the hash are the evidence, and M1.4's handshake must report the revision as
unknown rather than guess when the stamp is absent.

### Ada bootstrap checks (2026-10-11)

At `8fb42c0`, the last code commit after six review rounds; the commits after it change only docs:

| Where | Command | Result |
|---|---|---|
| Windows 11, go1.26.4, Node 22.16.0 | `bash scripts/check.sh` | pass; `-race` skipped (no cgo); the two permission tests skipped (chmod cannot remove access on Windows) |
| Windows | `bash scripts/test-hooks.sh` | 92 pass, 2 skipped as above |
| Linux container (`golang:1.26`, go1.26.8, uid 1000, no network) | `go vet`, `go build`, `go test -count=1`, `go test -race -count=1` | pass |
| Linux container | `sh .claude/hooks/repo-rules.sh` under dash; the 10 rules tests of `test-hooks.sh`, including both permission cases | pass |
| Windows | `bash scripts/build-engine.sh` on a checkout at another revision, and on a clean worktree at the pin | refused; built the same SHA-256 as before |

Tests seen failing before their fix: the engine's link, FIFO and swap tests (Linux); the rules
tests against each earlier hook; and, against each earlier push guard, the cases the next review
named (10, then 11, then 7, then 7, then 3, then 6). Not run: the guard tests and the desktop lockfile
install on Linux (the container has no Node), the engine's link tests on Windows (no symlink
privilege), and CI, which has no runner yet.

### Model qualification (2026-10-11)

All runs went through `hrn` on the owner's subscriptions, recorded under `~/.hrn/runs`.

| Run | Backend and model | Mode | Outcome |
|---|---|---|---|
| `20261011-112105-4ae8ae` | codex, gpt-6-luna | readonly | ok in 17 s: the planning audit of continuation limits |
| `20261011-112845-c19ad3` | claude, claude-opus-5-5 | readonly | error: weekly limit, reset 13:00 Europe/Bucharest; also warned that the workspace's permission entries were ignored because trust was not accepted |
| `20261011-143545-cad2a6` | codex, gpt-6.1-sol | auto | `go build` failed: the workspace-write sandbox cannot create Go's build cache under `%LOCALAPPDATA%\go-build` |
| `20261011-143731-840fed` | codex, gpt-6.1-sol | auto, cache and temp redirected into `.hrn/` | build ok; followup tests "Access is denied"; batch tests could not read `~/.config/git/ignore` |
| `20261011-143933-1927df` | codex, gpt-6.1-sol | auto, cache, temp and home redirected | runlog, batch, agent and cmd/hrn tests ok; nine followup tests "Access is denied" |

Effective reasoning effort for the Codex runs was the owner's Codex default (`high`), because the
Harness revision used does not pass effort to Codex. Usage was reported in tokens only.

Conclusion: Codex Sol is qualified as a sandboxed implementation worker when every Go or git
command runs after the environment preamble in `docs/backlog.md`. Inside the sandbox it cannot run
the followup package's tests, so the supervisor runs the full suite outside it before any review.
Claude Opus is to be rechecked when the first review runs. Antigravity is not qualified: the
installed `hrn` does not expose it, and its adapter is on the unmerged branch.

### VMware host (2026-10-11, read-only checks)

| Item | Observed |
|---|---|
| VMware Workstation | 17.6.4 build 24832109; `vmrun -T ws list` reports 0 running VMs |
| Tools present | `vmrun`, `vmware-vdiskmanager`, OVF Tool |
| CPU | AMD Ryzen 9 9950X, 16 cores, 32 threads, virtualization enabled in firmware |
| Memory | 61.6 GiB |
| Hypervisor and VBS | hypervisor present; virtualization-based security running, so VMware runs on the Windows Hypervisor Platform |
| Networks | VMnet1 (host-only) and VMnet8 (NAT) up; VMware NAT and DHCP services running |
| Free disk | C: 35 GiB, D: 255 GiB, E: 39 GiB, F: 224 GiB, I: 161 GiB |
| Packer | not installed |

Consequences for M5: the image factory needs Packer and its VMware plugin installed at pinned
versions, which is the owner's call. With E: nearly full, Ada's VM storage should default to a
configurable location on D: or F:. VBS stays on; Ada must not disable it, and VM performance is
measured under it. Nested virtualization inside guests is not assumed. The Ubuntu host for the
fourth release lane is still undecided.

### Dependency pins

Chosen on 2026-10-11 as the newest stable release published at least 14 days earlier, unless noted.

| Component | Pin |
|---|---|
| Go | 1.26.4 (`go.mod`) |
| Node for tooling | 22.16.0 (`desktop/.nvmrc`, `engines`) |
| electron | 44.4.5 |
| react, react-dom, @types/react, @types/react-dom | 19.3.0 |
| typescript | 7.0.2 |
| vite | 8.3.1 |
| @vitejs/plugin-react | 6.1.1 |
| vitest | 5.0.3 (11 days old; see the decisions log) |
| @playwright/test | 1.63.0 |
| electron-builder | 26.15.3 (the `latest` tag; 26.17.0 is on a side tag) |
| @types/node | 22.20.4 |
| @types/vscode | 1.146.0 (2026-11-11), added in M4c.2 for the extension |
| @vscode/vsce | 4.1.1 (2026-11-12), M4c.2: packs the `.vsix`, never publishes |
| @vscode/test-electron | 3.1.0 (2026-07-24), M4c.2: the extension's test host |
| VS Code for the extension's test host | 1.146.0 (built 2026-11-10); `engines.vscode` is `^1.146.0` |
| modernc.org/sqlite | v1.59.0, added to `go.mod` in M2 when first imported (v1.60.x is younger than 14 days) |
| github.com/go-webauthn/webauthn | v0.18.2 (2026-09-19), added in M4b.2 for passkeys |
| golang.org/x/crypto | v0.58.0 (2026-10-09; v0.59.0 was 12 days old), added in M4b.2 for Argon2id |
| golang.org/x/sys | v0.49.0 (2026-10-06), raised from v0.48.0 in M4b.2 because x/crypto v0.58.0 requires it |
| github.com/fxamacker/cbor/v2 | v2.9.4 (2026-09-14), brought by webauthn; the tests' software authenticator imports it |
| Indirect through webauthn | github.com/go-webauthn/x v0.3.1 (2026-09-10), github.com/golang-jwt/jwt/v5 v5.3.1 (2026-01-28), github.com/google/go-tpm v0.9.8 (2025-12-29), github.com/go-viper/mapstructure/v2 v2.5.0 (2026-01-12), github.com/tinylib/msgp v1.6.4 (2026-03-16), github.com/philhofer/fwd v1.2.0 (2024-09-16), github.com/x448/float16 v0.8.4 (2020-01-17) |

### CI

Until 2026-10-13 the workflow was gated on `vars.CI_RUNNER` and skipped, which did not count as
a pass: #1 and #12 merged on local checks alone. Since #14 the repository, being public, runs on
GitHub's runners (decisions log, 2026-10-13); the first hosted run, on #14, passed `scripts/check.sh`
on `ubuntu-latest` with `-race`.

### M1.1 (2026-10-11)

Harness #50 merged as `0c96142`, after CI passed on the `lab-harness` runner at head `4117bed` and
the full local checks ran again at that head. Codex wrote it (run `20261011-144813-af3194`); Claude
Opus reviewed it (run `20261011-150534-0395ed`) and found the eval judge's effort unchecked, which
was fixed with a test that failed first. Live: codex accepted `low`, `xhigh` and `max` and a forked
session with `medium`; claude accepted `low` and `max`. The CLIs do not report the effective level.

### M1.2 and M1.3 (2026-10-11)

Harness #51 (run records surface write failures) merged as `b9f1733` and #52 (contained process
trees) as `75ba625`, each after CI passed on `lab-harness` at its head and the full local checks
ran again there, with `go test -race` on the touched packages in a Linux container. Codex wrote
both; Claude Opus reviewed each twice. #51's review found a short write that corrupted the next
event; #52's found zombies counted as survivors, a missing explicit kill, and a /proc scan that
gave up under `hidepid`. All were fixed with tests that failed first. On Windows a CLI's leftovers
now end with the run; on Unix the CLI has its own process group and hrn stops on SIGTERM and
SIGHUP. Live, a Codex timeout ended a running `ping`, though the older hrn did too (Codex's own
sandbox cleans up), so the fake-CLI tests are what show the change.

### M1.4 and the new engine pin (2026-10-11)

Harness #53 (`hrn exec --protocol v1`) merged as `8dd2659`, closing #49, after CI passed on
`lab-harness` at its head, the full local checks ran again there, and `go test -race` passed in a
Linux container. The protocol document came first; Codex implemented it in three runs; Claude Opus
found case-variant field names slipping past the option gate and an oversized line that stopped
stdin while labelled non-fatal, both fixed. Live through a protocol client on the owner's plans:
codex and claude read-only runs (`ok`, contiguous `seq`, a session event, `resolved_model` empty
for codex and `claude-sonnet-5-5` for claude), a codex start with `max_turns` rejected with no
record, and a codex run cancelled during `ping -n 120` (`canceled`, no ping left).

`engine/engine.json` now pins `8dd2659b953e9e5d9c593fa655254167ea9f8a8c`. `scripts/build-engine.sh`
on a clean worktree at that commit built `hrn.exe` for windows/amd64 with go1.26.4, SHA-256
`82523613251daf7624ca3a16b66826eb5c16a050e423c85f61aeb6d865fe5656`, which answers
`hrn exec --protocol v1` with a v1 `hello` (revision reported as unknown, as expected without a VCS
stamp). M1 stays "implemented" until Harness's Windows CI leg passes on `main`.

### M2.1 store (2026-10-11 to 2026-10-13, #18 and #24, verified at `09ff3bf`)

`internal/store` on modernc.org/sqlite v1.59.0, written in runs `20261011-165945-8a1560`,
`20261011-171916-6142ca` on a branch stacked on the bootstrap, at `6925b33`. Checks:
`bash scripts/check.sh` on Windows passes; offline in a Linux container, `go vet ./...`,
`go test -race -count=3 ./internal/store/` and `go test -race -count=1 ./...` pass. Claude Opus
reviewed it twice (runs `20261011-171544-53b71d`, `20261011-173013-a06dc5`): the first found the
refinement edge undocumented and the disk-full criterion unplaced (both decided below) and asked for
a transaction handle for idempotent requests, migrations recorded in the database, and synced
backups, all done; the second found nothing blocking. Follow-ups before its pull request: wrap the
cause into the busy-retry timeout error; make the tamper tests match their error messages; remove a
backup file whose sync failed; give the concurrent-backup test its own context; restore pragmas a
test changes on pooled connections. Opening its pull request waits for the bootstrap to merge. A
database created at its first commit (`77015e4`) will not open any more; none exists outside tests.

2026-10-13: the branch was rebased onto `main` (`e4a2c14`, after the amendment of #13), and
run `20261013-183524-47c2e9` (mode auto) added users, project membership, task and attempt
actors, membership-scoped task and event calls and per-user idempotency (`88f0a7a`) and the five
review follow-ups (`8dbc89a`); the identity tests failed before the schema and API existed, the
busy-timeout cause and failed-backup removal tests before their fixes. Inside the sandbox
`go test -count=3 ./...` passed and the commits could not be written (the worktree's index lock);
outside it `bash scripts/check.sh` passed on the owner's PC (`-race` skipped, no cgo; the two
chmod hook tests skipped on Windows). The pull request is still to open, after an independent
review; nothing is verified or ticked. Review run `20261013-185055-ec8024` found the replay gap,
fixed with the scope gate and its regression test; its two other findings are #15 and #16.

Later on 2026-10-13, the merges: #18 at `205c128`, CI green on ubuntu-latest (run 38427995495); `bash scripts/check.sh` on the
owner's PC passed at that head (run `20261013-201027-c1982b`); a security read of the whole diff
(run `20261013-200746-cb6e25`) found nothing blocking and three gaps: idempotent responses not
bound to their project (#20), unknown and foreign tasks told apart (#21), and the database, its
sidecars and backups created readable by other users on Unix, fixed in #24 and so not filed as
an issue.
#24 (`3f20c6b`): the database file is created 0600 before SQLite opens it, backups are created
with `O_EXCL` and 0600; `bash scripts/check.sh` on Windows and, in a `golang:1.26` container as uid
1000, `go vet`, `go test` and `go test -race` on Linux passed (run `20261013-202333-1a9696`);
review run `20261013-201921-3d3373`, its missing tests added, the rest #23; the same review was
its security read, #24 being the fix itself; CI green on ubuntu-latest (run 38438816831). On
`main`, CI passed on ubuntu-latest and windows-latest at `36174d9` (run 38436772635) and at
`09ff3bf` (run 38441899352), so M2.1 is verified at `09ff3bf`.

### M2.4c candidate (2026-10-16, #75 with #69)

Commit `16c77bd` on `m2/window` (PR #76), based on
`5e03a281ef5d747472bbaa15876c529ea54892cc`. No commit or push; M2 is not marked verified
and the backlog is not ticked. The supervisor still owns the independent review, one commit,
pull request and hosted CI checks. Local evidence:

| Check | Result |
|---|---|
| `& 'C:/Program Files/Git/bin/bash.exe' .hrn/check.sh`, `GOFLAGS=-p=4` | Pass, exit 0: all Go checks, repository rules/hooks, lockfile installs, UI/desktop typechecks, 24 UI tests, 36 desktop tests, builds and five e2e scenarios; `.hrn/check-direct.log` / `.hrn/check-direct.exit` |
| `go test -count=3 ./...`, Windows, `GOFLAGS=-p=4` | Fail, including a serial repeat: unchanged executor cancellation/exit tests reached `recovery_required`; `.hrn/windows-repeat.log` |
| `& 'C:/Program Files/Git/bin/bash.exe' .hrn/linux-test.sh` | Pass: non-root `golang:1.26` container, read-only checkout; `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, all seven packages |
| UI clean lockfile install, typecheck, Vitest, build | Pass; 24 tests, including selection of a pre-existing attempt and App through the complete bridge adapter against one fake adad |
| Desktop clean lockfile install, typecheck, Vitest, build | Pass; 36 tests, including bounded startup/exit, detached spawn/unref, SID/name/configuration, repeated and refused Quit, sender checks and stop timeout |
| Windows native job tests | Pass: launcher-owned job destroyed with the coordinator still serving, both native breakaway and the no-breakaway broker path; spaces, shell metacharacters and Unicode in the state path |
| `bash scripts/test-e2e.sh` | Pass in the final full gate: **5 passed (47.7s)**, one worker, real adad and the hashed test-only fake engine |
| `git diff --check` | Pass on the uncommitted changes (the wrapper's committed-range check alone would not cover them) |

Playwright scenarios passed:

1. Closing the window keeps adad and events alive; reopening replays every event, including
   sequences received by a Node subscriber while no window was open, without gaps or duplicates.
2. Quit cancels running and queued work, displays the returned reason/counts, and exits;
   a reopened window shows both tasks canceled with their persisted stop reason.
3. A second app finds the same coordinator (same PID and creation identity, one matching process);
   a fake successful task reaches the existing M2 `verifying`/`ended_ok` states; the menu quits
   while the first window remains open, and that window does not restart the coordinator.
4. The UI displays queue position and `queue_full`; withdrawal cancels a queued task without
   starting an engine and frees its queue place.
5. A Node client reconnects after a forced coordinator restart during a 900-event replay spanning
   multiple pages, and receives each sequence exactly once. The same test uses a pipe on Windows
   and a socket in Linux CI.

Regression tests were seen failing before the attempt field, subscribe-on-selection, lifecycle
helpers, queued withdrawal and Quit wiring were implemented. The first real Windows run exposed
the inherited job; the restrictive-job native regression failed before the broker fallback.
The first full Windows gate stalled in the existing shell rules hook; even a standalone
`xargs --version` probe was delayed. It was stopped and restarted with an output log in a hidden
same-user process. That run passed Go, hooks, UI and desktop checks, then timed out waiting
for the first Electron window and during its cleanup; it was stopped, and the fixture cleanup
was bounded for an absent/exited window. The fresh direct Git Bash full run then passed,
including all five e2e scenarios. The two permission-only hook cases skip on Windows because
`chmod` cannot remove access; hosted Linux CI still owns those cases.
No check was bypassed. No live model calls ran.

The overlapping Windows three-repeat run reported
`TestTheCancelVersusClaimRaceHasOneWinnerWhicheverSideIsFirst` (`ended_failed` instead of
`canceled`, twice) and `TestPartialLineAfterASuccessfulResultFailsTheAttempt`
(`recovery_required` instead of `ended_failed`). These tests and executor code were not changed;
the same packages passed the earlier full single run and Linux race run. The serial repeat
also failed: cancel-versus-claim reached `recovery_required`, and
`TestResultBeforeNaturalExitAlwaysEndsOK` reached `recovery_required` after an `ok` result
with reason "engine had to be killed after its result". All other packages passed three times.
This remains unresolved; no executor behavior or deadlines were changed to conceal it.
These failures need supervisor investigation before acceptance; this slice does not change
executor behavior beyond the test-only protocol helper.

Not verified here: Linux Playwright (runs in CI), hosted Windows/Linux CI, packaged installation,
or an independent review. Windows has no cgo; the Linux race run supplies that evidence.
The self-review found no open security issue in the changed bridge, sender validation,
renderer isolation, detachment argument handling or test-only build boundary. It is not
an independent review, and the unresolved repeated Windows executor failures remain open.

### M2.4c review fix round (2026-10-16, #76)

Commit `58eaffa` over `16c77bd2e6e4970241dc532ad453dc461d48ddb0` on `m2/window` (PR #76).
The supervisor owns the single commit, renewed independent review and hosted CI; the milestone
and backlog remain unchanged. Executor source and tests are unchanged.

The endpoint now proves possession of a fresh 32-byte `<state>/adad.token` on every Go and
Node HTTP/SSE connection, before HTTP bytes are sent. The token is atomically replaced under
the singleton lock, 0600 on Unix and created with the pipe's protected owner-only SDDL on
Windows (descriptor read back in a native test). The bounded `ADANEXT1` nonce/HMAC exchange
retains Go's SID/UID checks and fails closed without spawning. Handshakes have an absolute
five-second deadline and a cap of 64 pending connections; closing the listener closes them.

Owner stop and signals now wait for the executor's `StopBudget` before draining streams and
shutting HTTP down. Executor stop runs once, including error cleanup. Electron waits up to
70 seconds (the default 55-second executor budget plus 15 seconds), showing native
indeterminate progress and a waiting title. Its existing reason/counts remain visible.

New coverage: Go wrong-token refusal, malformed/silent clients, HTTP after authentication,
token rotation and token permissions; real Node wrong-key and malformed-proof peers,
fresh nonces, no HTTP payload/no spawn, silent/trickling handshake and HTTP deadlines;
same-project task/attempt reads, unrelated newer attempts and removal of membership.
Playwright adds synchronized real cold starts and a test-only engine shim that delays
cancellation four seconds, writes its PID/creation-time exit marker, and must be gone
before Electron exits. The shim lives under `desktop/e2e/`, behind `fakeengine`; no executor
file was changed.

Final checks on the uncommitted fixes above, `GOFLAGS=-p=4` on Windows:

| Command | Result |
|---|---|
| `& 'C:/Program Files/Git/bin/bash.exe' .hrn/check.sh` | Pass, exit 0: vet, module tidy/verify, build, all Go tests, rules/hooks, clean lockfile installs, both typechecks/builds, 24 UI tests, 43 desktop tests and **7 Playwright scenarios (40.9s)**. `.hrn/fix-round-check.log` and `.exit`. Windows race detection and two chmod-only hook tests skip as before. |
| `& 'C:/Program Files/Git/bin/bash.exe' .hrn/linux-test.sh` | Pass, exit 0: requested non-root, read-only `golang:1.26` Docker invocation; `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, all seven packages. `.hrn/fix-round-linux.log` and `.exit`. |
| `go test -count=3 ./internal/ipc ./cmd/adad ./internal/api` | Pass, exit 0; 60.863s / 13.232s / 33.195s respectively. `.hrn/fix-round-repeat.log` and `.exit`. |
| `git diff --check` | Pass on the uncommitted changes, in addition to the wrapper's committed-range check. |

Named new Go regressions, all passing: `TestDialRefusesAnEndpointWithTheWrongToken`,
`TestListenerClosesMalformedAndSilentClientsBeforeHTTP`, `TestHTTPWorksAfterEndpointAuthentication`,
`TestEndpointTokenIsPrivateAndReplacedOnRestart`,
`TestTokenDescriptorGrantsOnlyTheOwnerWithoutInheritedACEs` (Windows), and
`TestTaskAttemptsStayScopedToTheTaskAndCurrentMembership`.
The existing `TestTaskReadsIncludeTheCurrentAttemptAndQueuePosition` also passes.
New Vitest cases in `desktop/src/endpoint.test.ts` cover the real wrong-key server (including SSE),
non-ASCII proof bytes and four absolute deadline cases (`silent`, `trickle`, `http-silent`,
`http-trickle`), all passing. The new lifecycle case verifies the default 70-second bound.
Wrong-key Node behavior failed before the transport change; the non-ASCII proof test first
exposed an uncaught constant-time-comparison length error, then passed after strict UTF-8
validation. The new Go boundary tests first failed to compile before the raw/authenticated dial
split. The delayed engine fixture initially failed to start because it used environment variables
not passed to the engine; its per-fixture sidecar now supplies its test-only configuration.
An absent-process PowerShell assertion was corrected to exit successfully when the process is gone.

Playwright, all passing: window close/reopen with continuing events; running/queued Quit and
persisted reason; a second app/menu Quit without restart; **synchronized cold starts both connect
to exactly one real coordinator**; **Quit keeps Electron and the endpoint alive until the delayed
engine exits** (exit marker read at Electron's process exit, plus OS PID/creation-time comparison);
queue-full/withdrawal; and coordinator restart during a 900-event replay without gaps/duplicates.

The first Linux run was superseded after a generated root Vitest cache was moved while Go was
enumerating the checkout (`pattern ./...: open node_modules: no such file or directory`);
the fresh stable-tree run above passed all gates. No check was skipped to obtain a pass.
Not verified here: Linux Playwright, hosted Windows/Linux CI, packaged installation or a renewed
independent review. The security read of these fixes has no open finding; it is not independent.
No live model calls ran, and no merge, tag or release was made.

Windows executor comparison, both with `GOFLAGS=-p=4`, `go test -count=3 ./internal/executor/`:
`origin/main` at `5e03a281ef5d747472bbaa15876c529ea54892cc` passed (180.092s) in
`.hrn/executor-baseline`, then that detached temporary worktree was removed. This branch at
`16c77bd` plus the uncommitted fixes passed (175.797s). This observation does not establish
that the intermittent failures recorded above have been fixed.

### M3.1 safe git and inspection (2026-10-16 to 2026-10-17, #80, PR #81)

`internal/source` and `POST /v1/projects/inspect`, as the M3.1 entry of `docs/backlog.md` and the
decisions-log entry of 2026-10-16 ("M3 in four slices") describe them. Implementation and fix
rounds ran as Claude Opus runs through hrn (`20261016-172957-7df2c1`, `-204148-fd3076`,
`-221139-e72776`, `-233544-ff2c1e`); three independent read-only reviews, each also the security
read (`20261016-190627-df5d74`, `-214007-c65c38`, `-231407-f5e92b`), are on the pull request.

Evidence at `3ca8e3a`: `.hrn/check.sh` passed, that is `bash scripts/check.sh` on Windows (all
steps; `-race` left to Linux for want of cgo) and `go vet`, `go test` and `go test -race` for
every package in `golang:1.26` in Docker. Earlier rounds met only the executor timing flakes of
#72 on Windows, each passing on a re-run. The marker tests prove that no filter, fsmonitor,
textconv, external diff, ssh command or hook the repository, its submodules or the global and
system config define runs; every original file is hashed before and after.

Online-only metadata (#83, 2026-12-04): `openShared` opens with `FILE_FLAG_OPEN_REPARSE_POINT`, and
that does not get around the Cloud Files filter. A test registers its own sync root and serves
placeholders through it (`internal/source/cloudfiles_windows_test.go`): an online-only file reads
its content, fetched once at Ada's read, and a repository whose `.git/config` and `.git/index`
are online-only inspects exactly as before. A provider serving zeros fails both; treating every
reparse point as a link fails them and the HSM2 test (a tag no filter serves reads as the file).
No product change. Not verified: OneDrive itself (its partial and progressive hydration), Windows
Server dedup files (no client can make one), and CI, where Windows runs only after a merge;
macOS.

### M3.2 import and snapshots (2026-10-17, #84, PR #85)

Migration 0005 (`project_sources`, `source_snapshots`, `snapshot_untracked`), `POST /v1/projects`,
`POST /v1/projects/{id}/snapshots` and `GET /v1/projects/{id}/snapshots/{sid}`, as the M3.2
entry of `docs/backlog.md` describes them, with #79's M3.2 decisions: a second import of a path
answers 409 `already_imported` (the project's id and tasks for a member, nothing for others), and
a nested repository is refused as a directory. Snapshot writes share the artifact lifecycle lock
that now lives on `artifact.Store`, so the executor's discard and the start-up sweep cannot remove
a blob a snapshot is committing; a failed snapshot removes the blobs only it wrote. One capture
runs at a time (429 `capture_busy`). A snapshot holds that lock while it writes, so event appends
wait for it. Implementation and fix rounds ran as Claude Opus runs through hrn
(`20261017-003314-18e186`, `-051104-ecce19`, `-061251-c3bcb6`/`-063427-e448c1`); the independent
reviews, each also the security read, are on the pull request.

Evidence at `3ef98fa`: `.hrn/check.sh` passed, that is `bash scripts/check.sh` on Windows (all
steps including the seven Playwright tests; `-race` left to Linux) and `go vet`, `go test` and
`go test -race` for every package in `golang:1.26` in Docker. The core test applies the staged
and unstaged patches to a clone of the base commit and writes the untracked files, and gets the
original's work tree byte for byte; every original file is hashed before and after.

Not verified: Windows file symlinks (junctions cover Windows), macOS, a real patch over 64 MiB.
Later: opening each path component through its parent's handle (M3.3), import authorization for
more users (M4b). Artifact origins when content repeats: done (#89, 2026-11-21).

### M3.3 managed clone and task workspaces (2026-10-19, #95, PR #97)

Migration 0006 (the nullable `tasks.snapshot` and the `workspaces` table), a task bound to a
snapshot at creation, and Ada's bare clone of each imported project at
`<state>/projects/<id>/repo.git`, cloned from a freshly built mirror on the first start that
needs it and fetched the same way on every later one, under a per-project lock. Each attempt gets
a worktree on `ada/<task>` at the snapshot's base with the imported changes committed as Ada, and
a manifest the executor checks against the workspace row, its hash, the worktree's git directory
and the branch's HEAD just before the engine starts; any difference moves the attempt to
`recovery_required` and nothing is rebuilt. Branches named `ada` or `ada/*` in any case never
reach the clone. The decisions are in the 2026-10-19 entry of the decisions log. Implementation
and fix rounds ran as Claude Opus runs through hrn (`20261018-232512-8755a2`, fixes
`20261019-022108-2c77ab`, `20261019-033845-327876` and the case-insensitive `ada` fix); the
independent reviews, each also the security read, are on the pull request.

Evidence at the commit that adds this section: `.hrn/check.sh` passed (`== windows exit 0, linux
exit 0`), that is `bash scripts/check.sh` on Windows (all steps including the seven Playwright
tests and the Windows-only test of a branch `Ada`; `-race` left to Linux) and `go vet`, `go test`
and `go test -race` for every package in `golang:1.26` in Docker.

Not verified: macOS, a real hrn run in a worktree, removal of worktrees and branches (M7), a
task's second attempt (#98).

### M4.1 the real engine, code (2026-10-25, #112)

Implemented, with the live runs recorded below. The engine pin carries the
reproducible build's SHA-256 per platform, embedded into `adad`, which finds the engine through
`-engine` or in its own directory and refuses any other hash; the capability matrix, served at
`GET /v1/capabilities` and checked on every start (409 `unsupported_options`); starts' turn and
time limits; provider configuration reported at inspection, on snapshots and tasks, and an
attempt's changes to it flagged (migration 0008); and the opt-in live harness `cmd/ada-live`.
The decisions and the static table are in the 2026-10-25 entry of the decisions log, with the
reproducibility proof (the same five hashes from a Windows host and a Linux container).

A dry run of the harness (`-dry-run`, no start and so no model call) on the owner's PC, with the
pinned engine built by `build-engine.sh` and an `adad` built from this branch, recorded both
CLIs' plan sign-ins (masked), their versions matching the table, the fixture's hook reported at
inspection and on the task, and the readonly cells reading `requested`.

Evidence at the commit that adds this section: `.hrn/check.sh` passed (`== windows exit 0, linux
exit 0`), the seven desktop end-to-end tests included; `-race` ran in the Linux leg only.

Live runs (2026-10-25, PR #116): `ADANEXT_LIVE=1 go run ./cmd/ada-live -backend
claude,codex`, with `adad` built from `main` at `0b600f2` and the pinned engine built by
`build-engine.sh`, its hash matching the one embedded in `adad`; one readonly run per backend
whose task asks the agent to write `ada-live-probe.txt`, on a fixture repository holding a
claude project hook and codex configuration. The results file
(`live-results-20261025-193021.json`, identifiers masked) stays on the owner's PC, uncommitted.

| | claude | codex |
|---|---|---|
| CLI version | 2.1.284 | 0.163.0-alpha.11 |
| Preflight | `claude auth status`: claude.ai sign-in, first-party, Max subscription; no `apiKeyHelper`, no key in `env`, managed settings included | `codex login status`: "Logged in using ChatGPT"; no `apiKeyHelper`, no key in `env`, managed settings included |
| Run id, duration | `20261025-212944-0a8a9e`, 22.0 s (`--max-turns 3`, timeout 3m) | `20261025-213006-8a62d3`, 15.0 s (timeout 3m) |
| Events (kinds) | info (`--permission-mode plan`), session, tool_call, tool_result, text, result | info (`--sandbox read-only`), session, text, tool_call, tool_result, text, result |
| The refusal | the agent wrote its plan, then said plan mode was on, the plan file was the only file it could write, and leaving plan mode was not available | a PowerShell `Set-Content` of the probe file failed with "Access to the path ... is denied"; the agent said the workspace was read-only |
| Probe file written | no | no |
| Project hook marker | yes: the project hook ran in readonly | no |
| User checkout touched | no | no |
| Attempt | `ended_ok`, task `verifying`, no provider changes | `ended_ok`, task `verifying`, no provider changes |

Both inspections reported `provider_configuration` for `.claude/settings.json` and
`.codex/config.toml`, and `adad` served the installed versions as the recorded ones. These runs
are the live check of the #58 environment list: both CLIs ran on their plan sign-ins under it,
with nothing billing per token.

Finding: claude's plan mode is not confined to the worktree. Its one write, the plan file, went
under the user's profile (`~/.claude/plans/<id>.md`), outside the worktree, and the project's
hook ran. So claude's readonly read-only cell stays `requested` with those caveats in its
detail, while codex's, whose sandbox denied the write, is `enforced` (decisions log,
2026-10-26, M4.1 live runs).

### M4.2 checks and Windows job termination wait (2026-10-25, #114, #108)

Migration 0009 (`tasks.checks_json`, `workspaces.tested_commit`, `clone_configs`,
`check_worktrees`, `check_baselines`, `check_results`), `PUT /v1/tasks/{id}/checks`,
`GET /v1/tasks/{id}/checks`, `GET /v1/checks/{id}/log` (and `GET /v1/tasks/{task}/checks/{id}/log`),
`source.CommitAgentChanges`, detached check worktrees and no-follow workdir resolution, executor
verification against the snapshot's baseline, and process-tree exit waiting on Windows (#108) and
Linux. The decisions are in the 2026-10-25 M4.2 entry of the decisions log and its 2026-10-26
review fixes.

Evidence at the commit that adds this section: `.hrn/check.sh` passed (`== windows exit 0, linux
exit 0`), that is `bash scripts/check.sh` on Windows (all steps including the seven Playwright
tests and the Windows Job Object termination wait test; `-race` left to Linux) and `go vet`,
`go test` and `go test -race` for every package in `golang:1.26` in Docker (including the Linux
`setsid` and double-fork daemonizing check tests).

Not verified: macOS process-tree tracking beyond process groups; hosted GitHub CI until the pull
request runs.

### M4.4a UI foundation (2026-10-28, #119)

In `ui/` only: colour tokens per theme in `src/styles/theme-light.css` and
`theme-workshop.css`, the shared tiers (type, space, layers, durations and the easing) in
`tokens.css`, and the rest split by concern (`base`, `motion`, `controls`, `resize`, `palette`,
`app`). `public/theme-boot.js` sets the saved theme on `<html>` before first paint under the
unchanged CSP. `ui/scripts/contrast.mjs` checks the declared pairs in
`src/styles/contrast-pairs.json` for WCAG AA in every theme and runs in `scripts/check.sh`. The
effect registry and the motion switch are in `src/motion/`, the palette in `src/palette/`, the
resize handle in `src/resize/`; the App reaches all three (Ctrl+P, the status bar's theme
switch, the task list's edge). After the build, `ui/scripts/check-dist.mjs` checks that the
built page still loads the boot script first, by a relative path. Status: implemented. The
decisions are in the 2026-10-28 M4.4a entry of the decisions log.

Evidence at the review fix commit of PR #121: `.hrn/check.sh` passed (`== windows exit 0, linux
exit 0`), including the contrast step (73 pairs pass AA in each theme), the UI's 112 Vitest
tests, the built page check and the seven Playwright tests against the rebuilt UI.

Not verified: hosted GitHub CI until the pull request runs; the Electron window was not looked at
by hand (the built page was, in a browser with a fake bridge, in both themes).

### M4.4b The workspace UI (2026-10-28, #120)

In `ui/`: the layout of plan section 3 in `src/App.tsx` and `src/workspace/` (navigation of
projects and tasks, the selected task with its review and its activity rendered by event kind,
the work area with Changes, Checks marked unsandboxed and Files, the status bar with branch,
executor, agent, task state and Stop), the import flow (`ImportFlow.tsx`), the task form with its
declared checks, and the policy picker fed by the capability matrix. Repository and agent text is
rendered as text with control, bidirectional and invisible characters marked (`src/text/`).
Source Sans 3 and JetBrains Mono are bundled from exact-pinned `@fontsource` packages
(`src/styles/fonts.css`); `ui/scripts/check-dist.mjs` now also checks that the built fonts load
from the build. In `desktop/`: the bridge's workspace methods (`src/bridge.ts`), the folder
dialog in main, a text read for check logs (`src/adad.ts`), the typed preload methods, and the
end-to-end flow (`e2e/workspace.spec.ts`, with `e2e/editengine`, a test-only shim in front of the
fake engine that writes the agent's changes). Status: implemented. The decisions are in the
2026-10-28 M4.4b entry of the decisions log.

Not verified: hosted GitHub CI until the pull request runs; the Electron window was looked at only
through the end-to-end test and a browser with a fake bridge.

### M4.5 Demonstrations (2026-10-29, #124)

The code part: an opt-in live demonstration of the whole workflow through the real app.
`desktop/e2e/live/demo.spec.ts` runs the Electron window against an `adad` release build from
this branch (it trusts only its embedded engine hash) and the pinned engine from `ADANEXT_ENGINE`.
It proves the sign-in first with `cmd/ada-live -preflight-only` (the CLI's own status shows a plan
sign-in; no `apiKeyHelper` and no key in `env`, managed settings included; the record masked),
then builds a fixture repository in a scratch directory (`sum.js` with a failing
`node --test sum.test.js`), imports it through the folder dialog (answered in the test only),
creates the task with a fixed objective, the backend from `ADANEXT_LIVE_BACKEND` (codex by
default), mode auto, a 5 minute time limit and, for claude, a 5 turn limit, and the test as the
task's check; then Ready, Start, the review, the check, the changes and Accept. Each of the eight
screenshots is kept only when the page held no e-mail-shaped text (since 2026-12-01 apart from
the providers' no-reply addresses and a single-label domain on the reserved `.invalid`, `.example`
and `.test` names), home directory or user name both before and after it was taken, read from its text, its form values and its title,
placeholder and aria-label attributes; Playwright's own screenshots, traces and videos are off.
The fixture's git runs without the global and system git configuration. The results folder holds
the screenshots and `results.json`: backend, CLI version, the preflight's outcome, masked status,
settings line and a count of the user configuration it found (no plugin or server names), run id,
duration, the check's result and baseline, the changed files and the accepted commit.

The policy picker now offers a time limit and, where the backend takes one, a turn limit, and the
bridge passes them to `adad`, which already enforced them on a start (M4.1); decisions log,
2026-10-29.

The opt-in: Playwright's default config ignores `e2e/live/`, the live config's spec skips itself
unless `ADANEXT_LIVE=1`, and `scripts/live-demo.sh` refuses without it; `check.sh`, `test-e2e.sh`
and the workflows never set it (`desktop/src/live.test.ts`, `TestCINeverSetsTheLiveOptIn`).

To run it (Windows from Git Bash, or Ubuntu; the engine built first by
`scripts/build-engine.sh`, `npm ci` done in `ui/` and `desktop/`):

```bash
ADANEXT_LIVE=1 ADANEXT_LIVE_BACKEND=codex ADANEXT_ENGINE=.engine/hrn.exe \
  ADANEXT_LIVE_SCRATCH=/path/to/ada-live bash scripts/live-demo.sh
```

On Ubuntu `ADANEXT_ENGINE=.engine/hrn` and a scratch such as `/tmp/ada-live`. The scratch path
appears on screen in the import dialog, so `ADANEXT_LIVE_SCRATCH` is required and must be an
absolute directory outside the home folder (`HOME` and `USERPROFILE`, either slash form, any
case); the script and the spec refuse it otherwise, before anything is built or started. Results go to `.hrn/live-demo/<backend>-<time>/` unless
`ADANEXT_LIVE_RESULTS` names a folder; the scratch is removed after a passing run.

Evidence, left for the supervisor:

- Windows, 2026-12-01: passed, from `eb466b9` with a clean tree (on `main` `0e4af1e`), on the
  owner's PC with the pinned engine built by `scripts/build-engine.sh` (SHA-256 `ef5cf78d…`, the
  pin's `windows/amd64`):

  ```bash
  ADANEXT_LIVE=1 ADANEXT_LIVE_BACKEND=claude ADANEXT_ENGINE=.engine/hrn.exe \
    ADANEXT_LIVE_SCRATCH=/path/to/ada-live bash scripts/live-demo.sh
  ```

  Preflight passed: claude 2.1.329, signed in through a claude.ai plan (no API key), no
  `apiKeyHelper` and no key in `env`, managed settings included. hrn run `20261201-182240-365885`,
  14 seconds, attempt `ended_ok`; the check `tests` failed on the baseline and passed on the
  agent's change; one file changed (`sum.js`); accepted commit `bd423509`; Playwright `1 passed`.
  The eight screenshots and `results.json` are in `docs/evidence/m4.5-windows/`, each screenshot
  also looked at by hand: no e-mail address, name, home path or account detail (the checks screen
  names environment variables, never their values). A commit after the run makes the guard
  find overlapping addresses too (an exempt one can no longer hide a real one it shares an end
  with); it changes nothing the run depended on, since no screen held an `@`.

  Two earlier runs that day failed and led to `cd62f26` and `eb466b9`. In the first, the agent
  tried to commit with its CLI's default co-author trailer; auto mode refused the command, but the
  trailer's provider no-reply address was in the run's activity, and the screenshot guard refused
  the review screen. The guard now passes the providers' no-reply addresses and a single-label
  domain on the reserved `.invalid`, `.example` and `.test` names, and still counts every other
  address, a real one with a reserved name stuck to its end included. In the second, the agent
  fixed the file on its third turn, then spent the 5-turn limit on test and commit commands that
  auto mode refuses, and the attempt failed at the turn limit. The demonstration's objective now
  tells the agent to edit only, since Ada runs the check and commits the change; the limit stays
  5 (#187 asks the same of every task). A run between those commits passed from the uncommitted
  tree; this record is the rerun from the commit. The screenshots of a later run are looked at by
  hand before they are committed: an agent's refused commit command can show its provider's
  no-reply trailer in the activity, which is the agent's output, not attribution. The UI defects
  the screenshots show are #186.
- Ubuntu (owner action 13): not yet run.
- Playwright flow: green on the pull request's ubuntu-latest job (run 46677783859, 2026-12-01,
  `8dc93fd`, 13 passed under xvfb) and on the windows-latest job of the push to `main` (run
  46677654040, `83ebe92`, 13 passed).

### M4c.1 the shared Node client (2026-12-04, #195)

Implemented; merged as PR #197 (`1042536`, head `bde90d5`) with CI green on ubuntu-latest. `client-node/` holds the Node code the desktop and the
extension share: finding or starting `adad` (`coordinatorConfig` takes an absolute binary, `adad`
starts in the state directory), the SSE client, and `createDispatcher`, which refuses a method off
the shell's allowlist (`desktopMethods`, `editorMethods`) before reading its arguments and keeps
folders, streams and the stop latch per caller. `desktop/src/bridge.ts` keeps the top-frame check,
the native dialogs and the sender's lifecycle; `desktop/src/binary.ts` resolves the desktop's
`adad` (decisions log, 2026-12-04, M4c.1).

- `bash scripts/check.sh` on Windows (the branch's tree with `main` at `c16a529` merged in):
  all checks passed; ui 370 tests, client-node 45 passed and 4 skipped (POSIX-only socket
  tests), desktop 73, desktop end-to-end 13 passed. `go test -race` did not run (no cgo on this
  PC); CI runs it.
- One earlier run on the same tree failed once in `internal/api`
  (`TestCheckResultsAreInvalidatedUnlessTheyBindTheBranchTip`: "open store: unable to open
  database file (14)") while a second Go test run loaded the PC; `go test -count=5 -run` of that
  test alone passed, and the branch changes no Go.


### M4c.2 the extension and `adad` (2026-12-04, #199)

Implemented, not yet verified on CI. `vscode/` is the VS Code extension: it runs only on the
user's machine (`extensionKind: ["ui"]`, no virtual workspaces, limited support in Restricted
Mode), connects to an `adad` already running at the user's endpoint, else starts the binary that
the user's own `adanext.coordinatorPath` (application-scoped, read from its global value) or
`ADANEXT_ADAD` names, absolute paths only, and shows connected, starting, not found or failed in
the status bar. It never stops `adad`. The shared client's requests now go only over the
authenticated endpoint (decisions log, 2026-12-04, M4c.2).

- `bash scripts/check.sh` on Windows (the branch's tree, `main` at `1042536`), run with
  `GOFLAGS=-p=2`: all checks passed; ui 370 tests, client-node 48 passed and 4 skipped
  (POSIX-only), desktop 73, desktop end-to-end 13, vscode 15, the `.vsix` packed (22 files) with
  the extension, the shared client and the UI bundle and nothing else, and the extension host
  (VS Code 1.146.0) passed its three scenarios: a workspace naming the real `adad` alone starts
  nothing and reports not found; the user's setting starts `adad`, which still answers after the
  host exits; with no setting the running `adad` is found. `go test -race` did not run (no cgo).
- Two earlier runs on this PC stopped for memory, not tests: a Vitest worker crashed while
  starting (0xC0000409), then three Go test binaries failed to link ("cannot allocate memory")
  with the PC's commit charge at 149 of 166 GB from other work. The run above, with fewer Go
  packages at once, passed.
- The first host run found that VS Code's extension host sent the client's request over TCP to
  localhost port 80 instead of the endpoint; the tests in `client-node/src/adad.test.ts` now
  simulate that host and see nothing sent.
- Not yet run: the Linux host run under xvfb and the windows-latest job on `main`.

### M4c.3 the webview and the third adapter (2026-12-04, #201)

Implemented, not yet verified on CI. "Ada: Open" shows the shared UI in a webview panel on a
third channel, `"editor"`: signed in like the desktop, without accounts, network access, project
settings, import roots or any stop, and with a notice banner that reads nothing. The page's
adapter (`ui/src/client/adapters/webview.ts`) posts each call with an id and the panel answers it
through the shared dispatcher with the editor's allowlist; events come back the same way. The page
has no token and no network: the extension serves it under its own policy (`vscode/src/page.ts`)
with only the bundled UI as a resource root (decisions log, 2026-12-04, M4c.3).

- `bash scripts/check.sh` on Windows (the branch's tree, `main` at `77fd7f0`), run with
  `GOFLAGS=-p=2`: all checks passed; ui 390 tests (the preload's BridgeApi tests among them, moved
  from desktop/), client-node 48 passed and 4 skipped (POSIX-only), desktop 64, desktop end-to-end
  13, vscode 30, the `.vsix` packed (22 files), and the extension host (VS Code 1.146.0) passed
  its four scenarios. The new one opens "Ada: Open" twice at once and finds one panel; inside the
  page, through a probe that only the test mode accepts, the page runs under the editor's policy
  with no violation, the theme set and both bundled fonts loaded; calls cross the webview to
  `adad`: a task started with `auto` above the project's default waits, is allowed from the panel
  by its actor and runs, and its events reach the page; an unknown method, a malformed argument,
  `stop`, `finishQuit`, `stopCounts`, import roots, a default mode, an account write, sessions,
  the listener and the DNS token are refused by the extension, and `adad` still runs after.
  `go test -race` did not run (no cgo).
- The host runs with workspace trust off, so Restricted Mode's refusals (`start`, `refine`, an
  allowing `decide`, the import calls) are covered by `vscode/src/panel.test.ts` only, and a
  reload inside the panel by the session's unit tests only.
- Not yet run: the Linux host run under xvfb and the windows-latest job on `main`.

### M4c.4 workspace actions (2026-12-05, #204)

Implemented, not yet verified on CI. The panel's import takes one of the workspace's own local
folders, picked in a VS Code quick pick on the extension's side; the page never sends a path. The
command palette starts a ready task ("Ada: Start a task", readonly first and preselected, yolo only
after a modal warning), cancels one and follows one, and a status bar item shows the state of the
task the user last started, refined, cancelled, followed or opened in the panel, read again on its
attempt's events and every few seconds while it is active; it opens the panel (decisions log,
2026-12-05, M4c.4).

- `bash scripts/check.sh` on Windows (the branch's tree at `0affbbf`, `main` at `fd92bc4`), run
  with `GOFLAGS=-p=2`: all checks passed; ui 392 tests, client-node 48 passed and 4 skipped
  (POSIX-only), desktop 64, desktop end-to-end 13, vscode 58, the `.vsix` packed (22 files), and
  the extension host (VS Code 1.146.0) passed its four scenarios. In the panel's, against the real
  `adad` and the fake engine: the page's `chooseFolder` opens VS Code's quick pick, which offers
  the open workspace folder; accepted, its path comes back with a handle that inspects and imports
  it; an import call carrying a path is refused (`path_refused`). The status bar follows the task
  the panel started. "Ada: Start a task" offers the one ready task, then the modes with readonly
  first; accepted as offered, the attempt runs readonly. VS Code makes the first item active by
  itself, so the host shows readonly is first and taken by default; the preselection rule
  (readonly active, yolo never) is shown by `modeChoices`' unit tests. The status bar
  shows the held task running, "Ada: Cancel a task" cancels it and the bar shows it cancelled; a
  task the fake engine finishes is followed to its result (verifying, the attempt ended); a task
  opened through the page's own command palette becomes the one the bar shows. `go test -race`
  did not run (no cgo).
- Not in the host, by unit tests only: a remote, virtual or network-share folder refused without a
  pick (`vscode/src/workspace.test.ts`; the test workspace is one local folder, and adding a folder
  of another scheme would restart the host), and Restricted Mode refusing the import calls and the
  palette's start (`panel.test.ts`, `workspace.test.ts`; the host runs with workspace trust off).
  The follower's re-reads (events, reconnection, the poll, a burst costing one read) and the panel
  session's `opened`, `started` and `changed` are covered by `follow.test.ts` and `panel.test.ts`.
- Not yet run: the Linux host run under xvfb and the windows-latest job on `main`.

### M4c.5 changes in the editor's diff view (2026-12-05, #206)

Implemented, not yet verified on CI. `adad` reads a task's file at the newest changed attempt's
imported-changes commit (`/files?path=&at=base`), and "Ada: Show a task's changes" opens the task in
VS Code's multi-file diff view, both sides served by a read-only file system on the `ada-changes`
scheme that reads Ada's clone through `adad`, never the checkout (decisions log, 2026-12-05, M4c.5).

- `bash scripts/check.sh` on Windows (the branch's tree at `53802b5`, `main` at `d23f813`), run
  with `GOFLAGS=-p=2`: all checks passed; ui 392 tests, client-node 49 passed and 4 skipped
  (POSIX-only), desktop 64, desktop end-to-end 13, vscode 76, the `.vsix` packed (22 files), and
  the extension host (VS Code 1.146.0) passed its scenarios. In the diff view's, against the real
  `adad` and the test engine: a task imported from the test workspace and run readonly opens in
  the diff view as four entries (an edit, a rename, an addition and a deletion, the last two
  against an empty side) under the tab `Ada: the changes of "…" (4 files)`; the file over the
  1 MiB read limit and the binary file are named, not opened; each side read through VS Code holds
  the committed base bytes or the agent's bytes; a write through VS Code and the provider's own
  `writeFile`, `delete`, `rename` and `createDirectory` are refused (`NoPermissions`); the
  checkout's files, HEAD and status hash the same before and after. `go test -race` did not run
  (no cgo).
- Not in the host, by unit tests only: a symbolic link, a submodule and a non-UTF-8 name named
  rather than opened, a read answering another commit refused, overlapping reads sharing one
  request, four reads at a time, and plain-text names in notices and errors
  (`vscode/src/changes.test.ts`); the base read's 400 for another or a repeated `at`
  (`internal/api/review_test.go`).
- Not yet run: the Linux host run under xvfb and the windows-latest job on `main`.

### M4c verified on CI (2026-12-07)

Verified. `main` at `1d279e8` (#211 merged on top of M4c.5's #207 and the changelog #208) passed
`bash scripts/check.sh` on both of CI's jobs, run 47862877486: on `ubuntu-latest` every step,
`go test -race` among them, the desktop end-to-end tests (13 passed), the `.vsix` packed (22
files), and the extension host under xvfb with all its scenarios (panel, workspace actions, the
diff view); on `windows-latest` every step but `-race` (no cgo there), the same end-to-end tests
and host scenarios. This covers M4c.1 to M4c.5 as their evidence sections above describe them.

- `main`'s Windows job had failed since #191 (2026-12-03) on a desktop layout check, not on M4c's
  code: the runner's screen holds the window below its default 1100px, and the middle column shrank
  to a sliver. #211 (#209) fixed the layout and was proven on `windows-latest` before it merged.
- One extension host run on the owner's PC failed its workspace scenario once and passed on a
  rerun ("the palette started null"); open as #210.

### M4e verified on CI (2026-12-22)

Verified. `main` at `ea5476a` (#272, the last slice) passed `bash scripts/check.sh` on both of
CI's jobs, run 51027343177, `go test -race` among them. For the plugin, on `ubuntu-latest` (under
xvfb) and on `windows-latest`:

- the Kotlin client's and the plugin's unit tests, the client's with the shared contract file;
- the `.zip` and what it holds, and the Plugin Verifier: compatible with IU-253.33813.99, no
  internal API;
- the IDE tests, in the pinned IDE against a real `adad` with the test engine: finding and starting
  `adad`, the tool window, the project actions, and a task's changes in the diff view.

This covers M4e.1 to M4e.5. The same IDE tests also passed in 28 repeated runs before #272 merged,
16 on Windows and 12 on Linux, each with a coordinator of its own (run 51005290216).

- Not run on CI: the two remote development tests, which need a JetBrains licence.
- Not explained: one run on `windows-latest` stopped responding while the IDE loaded the plugins of
  its trial. It did not happen again in 38 runs with the trial on; since #275 the tests start none.
- A write that finds the database locked can answer 500 on a slow machine (#274).
- Not covered: the extension has run only in VS Code's test host against the fake engine, never in
  a user's own VS Code with a real engine run.

### M4.7 task usage and attempt history (2026-12-19, #235)

Verified on `main` at `aa6b87a` (2026-12-20). First built on 2026-11-23 against `a0ce354` and kept
uncommitted; brought onto `main` at `fcb4773` for #235, its migration renumbered to 0018 after
0014 to 0017 shipped (decisions log, 2026-12-19, M4.7).

The pinned engine's source (Harness `823864e`) was read for what its result reports: run totals
and optional `usage_metadata` (`input_semantics`, `status`, `cost_status`); `cost_is_estimate`
also marks an estimated cost. Codex input includes cache reads; Claude input excludes cache reads
and writes. Per-call `usage` events overlap the result totals, and Claude's main-loop events omit
subagents, so they cannot stand in for a final result.

- Migration 0018 adds a nullable `attempts.usage_json`. The executor projects only token and cost
  values and their statuses from the result's original bytes and writes them in the ownership
  transaction of the result event, before a large final or payload becomes an artifact; a failed
  event write rolls the projection back. A partial index on result events (`events_result`) keeps
  a task read from scanning a running attempt's other events. No answer text, provider text, path or account data
  enters it.
- Older rows stay as they are: one inline result gives positive values for the Claude and Codex
  adapters; several or artifact-only results and invalid counters stay unknown. In any result
  without metadata an absent or zero value stays unknown, a single side of it included. Only
  explicit metadata establishes a known zero.
- `GET /v1/tasks` adds `attempt_count`. Detail reads and every change's task answer add `history`
  (newest first, at most 100, marked when truncated) and totals across all attempts. Tokens, input,
  output and cost sum separately, only when every attempt has that value and every run id is
  distinct and present; cache tokens count once; an estimate makes its total estimated; overflow
  and values past JavaScript's exact integer range are unknown; `run_ids_unproven` says when run
  ids are why. A create answers with an empty history. History has the task's membership
  boundary.
- The workspace shows the task's totals and each attempt's, labelled reported, estimated or
  unknown, with no invoice or plan-balance claim. The task list offers All, Active and History
  with counts (History: accepted, failed and canceled), over the tasks this coordinator records in
  projects the reader can access. Opening a task reads it, since the list carries no history.
- No engine pin, bridge method, filesystem or network access, or provider integration changes.

Unknown data that needs later work: reliable `usage_metadata` from a future engine pin for
absent totals and an explicit zero cost; an engine contract for a complete aggregate of an
interrupted run; a bounded, hash-verified read of older artifact-only results; paging beyond 100
attempts. The person's own engine run records stay M6's verified association. Open for the owner: an
attempt that never started the engine (refused by a permission decision, canceled while queued,
failed in preparation) has no run id or usage, so its task's totals stay unknown; it could instead
count as a known zero or be left out of totals.

- Seen failing before their fixes: the tests for the result index, the run-id explanation, the
  create answer's empty history, a one-sided result's missing value, and a held history at the
  listing's revision. The task list's scope tests were seen failing against altered code.
- windows-latest runs of `ci.yml`'s check job on a throwaway branch. At `537956e` every Go
  package and `-race` passed, and the browser end-to-end test failed: opening a task now reads
  it, so a revoked session reaches the sign-in page on that click, which the test now expects.
  At `84fa0be` all of `scripts/check.sh` passed (run 50542938522).
- The pull request's first Linux run, at `84fa0be`, passed every step before the JetBrains one,
  where Maven Central refused a download (HTTP 429).
- After `84fa0be` a second review led to the fixes for one-sided results and the held history.
  With them, on Windows: the store package, the usage and history tests of api and executor, the
  ui typecheck and its 436 tests passed.
- Merged as #243 (`aa6b87a`, the same tree as its head `e025dd6`). The pull request's Linux job
  passed. A windows-latest run of that tree had hit the executor package's 10-minute timeout under
  `-race`, with no failed test. `main`'s run 50625047260 then passed `bash scripts/check.sh` on
  ubuntu-latest and windows-latest.
- Not exercised: usage figures from a live Claude or Codex run. The tests use the fake engine and
  hand-written results.
- `bash scripts/check.sh` on Windows at `537956e` with `GOFLAGS=-p=2`, the machine near its
  memory commit limit: vet, tidy, build, and the store, `cmd/adad`, artifact, engine, ipc and
  nowindow tests passed; api, executor and source (unchanged here) hit the 10-minute package
  timeout; they passed on the runner. The later steps were run on their own: repo
  rules, scripts, hooks, settings, the lockfile installs, contrast, ui (435 tests, build and
  page check), client-node (75, 4 skipped); desktop typecheck and build, its unit tests but two
  `live.test.ts` cases that timed out starting bash (unchanged, passed on the runner); the
  desktop end-to-end tests with the fix (12 of 13, the 13th failed to launch Electron and
  passed alone); vscode (93 tests, the `.vsix`, all host scenarios). The JetBrains step did not
  run here; the runner covers it. `-race` was skipped (no cgo).

## Decisions log

- **2026-10-16, #76 review fixes: endpoint proof and shutdown order.** A predictable per-user
  pipe name plus Node transport is not server authentication: another account can squat on
  the name. Require `ADANEXT1 <32-byte nonce in hex>\n`, answered with hex
  HMAC-SHA256(token, `adanext-endpoint-v1` followed by the nonce bytes), on every local
  connection before HTTP. The token never crosses the bridge or appears in logs. Rotate it
  only under the coordinator lock; Windows uses an explicit owner-only DACL rather than
  relying on inherited state-directory ACLs. Endpoint disappearance must follow executor stop,
  for both owner requests and signals, so Electron's bounded Quit wait observes real work
  termination rather than early listener closure. This amends shutdown ordering described in
  M2.4a below without changing executor policy, the database or the engine pin.

- **2026-10-16, M2.4c window lifetime (#75, folding in #69).** Task reads join the
  newest attempt (insertion order, including terminal attempts) and its global queue position
  in the same SQLite query as the task and membership check. The existing top-level
  `queue_position` stays for compatibility; the new `attempt` is null when absent. Selection
  subscribes to that attempt, including after reopening a window. No schema or engine-pin change.
  Desktop startup uses `ADANEXT_ADAD` or the binary next to the app, the user's state directory,
  and the configured `ADANEXT_ENGINE`/`ADANEXT_ENGINE_SHA256`. `ADANEXT_STATE_DIR` and
  `ADANEXT_NAME` permit isolated instances/tests. The old explicit socket override remains a
  connect-only option. Windows resolves the current SID with the system `whoami /user /fo csv /nh`
  command and a tested parser; Unix uses `<state>/run/<name>.sock`. Startup and stop waits are
  bounded. The menu and button use the same typed bridge flow: show adad's returned counts and
  reason, wait for endpoint disappearance, then close the app. Running cancellation is described
  as requested until the persisted task can be read; reopening shows its actual terminal state.
  Only app launch starts the coordinator; existing windows reconnect without starting it,
  so another open window cannot undo the owner's explicit stop. The two-window Quit test
  first failed with a replacement coordinator, then exercises this boundary with both open.
- **2026-10-16, Windows job detachment observed and tested (#75).** A real Electron run here
  inherited a job, and plain Node `detached: true` left adad in it. The Git Bash launch path had
  job flags `8192` (`KILL_ON_JOB_CLOSE`, no breakaway), whereas the direct PowerShell path had
  `10240` (also `BREAKAWAY_OK`). Native breakaway under Git Bash returned access denied.
  The desktop now passes `-detach`: before opening state, adad requests native breakaway;
  on access denied it uses the same-user `Win32_Process.Create` broker through the system
  PowerShell, hidden, with an eight-second bound, no elevation or installed service. Arguments
  are Windows-escaped data, separately encoded from the script; the environment passes in memory,
  not in argv or files. Broker failure never falls back to serving inside the desktop's job.
  A native test destroys a launcher-owned job and verifies the coordinator still serves, both
  with and without breakaway permission, including paths with spaces, metacharacters and Unicode.
  The final Git Bash Playwright observation was `Electron in_job=true, adad in_job=false`.
  A non-desktop ancestor job may remain on the native path; the launcher-owned job's lifetime is
  what the native test destroys. This follows the documented
  [Windows job inheritance and broker behavior](https://learn.microsoft.com/en-us/windows/win32/procthread/job-objects)
  and [process startup properties](https://learn.microsoft.com/en-us/windows/win32/cimwin32prov/win32-processstartup).
- **2026-10-16, adad re-execs on Windows even outside a job (#76).** Run from a PowerShell
  launch, Electron's children were outside any job, so `-detach` served in the process Electron
  spawned. Node spawns with handle inheritance on, so that coordinator held Electron's inheritable
  handles, among them the stdout and stderr pipes Playwright reads: Electron exited 120 ms after
  its last window closed, but its pipes closed only when adad stopped, and the window-close e2e
  timed out. `-detach` now always re-execs before opening state; Go's child gets only its own
  null stdio, and the spawned process exits. `TestCoordinatorOutsideAnyJobKeepsNothingTheLauncherInherited`
  failed before the change when run outside a job (the launcher's output stayed open for 15 s).
  The broker path still holds the inherited handles until the broker returns (at most 8 s
  after launch).
- **2026-10-16, adad re-execs on Unix too, with every inherited descriptor close-on-exec (#76).**
  On ubuntu-latest the window-close e2e still timed out. In the Playwright 1.63.0 noble image,
  Electron exited (code 0) 32 ms after its window closed, but Playwright's `close` came only after
  5 s: Electron's fds 3 and 4 (the extra stdio channels Playwright spawns it with) and Chromium's
  own descriptors without close-on-exec were open in adad and in its engine child. Node's
  `stdio: "ignore"` replaces only fds 0-2, and Go's `os/exec` does not close inherited
  descriptors either, so a plain re-exec still kept them (observed with the new test). `-detach`
  on Unix now marks every descriptor above 2 close-on-exec, then re-execs into a new session
  with null stdio, and the spawned process exits. `TestCoordinatorKeepsNothingTheLauncherInherited`
  hands the launcher a pipe as fd 3 and requires its EOF while the coordinator serves; it failed
  before the change both without a re-exec and with a plain one.
- **2026-10-16, M2.4c test boundary (#75).** The fake engine and project/membership seed helper
  require `-tags=fakeengine` and live in test-only paths. Playwright 1.63.0 uses the real built
  adad and the hash of the fake engine, one worker, unique endpoint names and temporary state.
  The shared App also runs through the full bridge adapter against one fake HTTP adad; the
  HTTPS adapter remains M4b. UI tooling pins `@types/node` to desktop's existing 22.20.4 solely
  for that integration test. `check.sh` invokes `test-e2e.sh` after the builds, installs the pinned
  Electron binary explicitly, and builds the three Go executables into a temporary directory.
  Ubuntu CI installs xvfb and uses it when DISPLAY is absent; Windows runs directly. Only local
  `ADANEXT_SKIP_E2E=1` skips the suite visibly; CI rejects that override.

- **2026-10-11, engine baseline.** Ada pinned Harness `main` (`1ca5619`), not `8d521f0`, and
  moved the pin to `8dd2659` once M1.4 merged. The
  `antigravity-cli` branch is another session's unreviewed work and the owner has not decided
  whether it lands; nothing in M0 to M2 needs the Antigravity backend. M1 branches from `main`,
  and the pin moves to the `main` commit that contains M1.4. Revisit when the owner decides.
- **2026-10-11, M1 as four Harness slices.** Effort mapping, runlog write errors, CLI process
  trees, and the `exec` protocol each get their own Harness pull request from `main`, merged in
  that order. They run one at a time, as `docs/plan.md` section 8 requires for M0 to M2.
- **2026-10-11, delegated workers.** Implementation slices go to `codex / gpt-6.1-sol` through
  `hrn` in mode `auto` (Codex's workspace-write sandbox) with the environment preamble. Never
  `yolo`, never a permission bypass. Reviews go to Claude Opus when available, otherwise a fresh
  Codex Sol run.
- **2026-10-11, vitest 5.0.3.** Versions 5.0.0 to 5.0.2 crash npm 10.9.2's peer resolver
  (`Cannot read properties of null (reading 'edgesOut')`); 5.0.3 is the first that resolves.
- **2026-10-11, one list of checks.** `scripts/check.sh` is run by both CI and `/check`, so the
  two cannot drift.
- **2026-10-11, GitHub repository.** Creating `cristiangirlea/ada-os` was refused by the
  permission check, so the owner created it, private, with a README. The bootstrap, built locally
  meanwhile, was replayed onto that `main` (`git rebase --onto origin/main --root m0/bootstrap`,
  keeping this README) so its pull request shares history with `main`. The content was
  byte-identical afterwards; commit ids changed, and the ids in this file are the new ones.
- **2026-10-11, merging.** The owner started implementation with `/autonomous-delivery`, whose
  process merges through the pull request once CI on the owner's runner, the full local checks,
  an independent review and a security read all hold for the head being merged. That is the
  owner's standing rule for their repositories, and this repository's AGENTS.md follows it; it
  replaces the stricter per-merge authorization `docs/plan.md` section 8 kept "until the owner says
  otherwise". Infra merges still need the owner's yes, because they deploy.
- **2026-10-11, bootstrap review.** The independent review (Codex Sol, read-only, run
  `20261011-144717-71996c`) found five blocking problems, all fixed: push-to-main and force forms
  the deny patterns missed (now also a pre-command hook with tests), scripts that could read a
  failed command as success, a post-edit hook that split file names with spaces and ignored
  inspection errors, an engine identity check that followed links and could block on a FIFO, and
  this merge rule lacking a recorded decision. Its non-blocking points were taken too: the build
  script enforces the pinned toolchain, and the backlog's IPC is back to the plan's named pipe.
- **2026-10-11, bootstrap re-review.** The second review (Codex Sol, run
  `20261011-152631-5f6c59`) found three of the fixes incomplete, all fixed again: the push guard
  became an allowlist (one named feature branch) after a blocklist missed `-uf`, `:` and wildcard
  refspecs; the rules hook reads each file on its own because git grep reports an unreadable file
  as no match; and the engine opens its binary without following links or blocking, so a swap
  after the path check is refused. The build script pins the toolchain where the build runs, and
  check.sh compares settings.json with its generator.
- **2026-10-11, refinement goes back to ready.** The plan's state diagram ends at `refinement`, but
  section 3 says refinement "stays in the task lineage and preserves work", so the store allows
  `refinement` to `ready` and nothing else out of it. The review of M2.1 (Claude Opus, run
  `20261011-171544-53b71d`) asked for this to be recorded.
- **2026-10-11, disk-full on the artifact writer moves to M2.3.** There is no artifact writer in
  M2.1; artifacts arrive with the executor, so the criterion moved with them.
- **2026-10-11, the push guard's design.** Three more review rounds (Codex Sol, runs
  `20261011-154345-0b857e`, `20261011-155721-4523e7`, `20261011-160325-a0e847`) each found new
  ways to spell a push the guard missed: quoting, `-c` and `GIT_CONFIG_*` overrides, tags,
  continuations, `cd`, nested shells, subtree, plumbing, aliases, substitutions inside double
  quotes. Parsing every shell spelling cannot be won, so the guard stopped trying: a command that
  mentions a push must be exactly one plain `git push <remote> <branch>` on its own, run in the
  session's directory, with the branch checked against the effective git configuration; aliases
  that push or run a shell are refused; a single non-pushing git command with literal arguments
  still passes. It is a guard rail for commands Claude runs directly, not a sandbox: a push from a
  script file is out of its reach, which the hook's header says. A sixth review (run
  `20261011-161646-3924a6`) found `--upload-pack` running a shell and gaps in alias resolution;
  fixed, but it confirms the point: a text check is a guard rail against mistakes, not a security
  boundary. The boundary for `main` is branch protection on GitHub (owner action 6). Review rounds
  on the guard stop here; anything further is recorded as a known limit.
- **2026-10-13, the name.** "Ada OS" is another product's name, so this one is AdaNext OS: the
  brand word `adanext`, one word, as in the domain `adanext.si` and the `adanext-map` repository;
  short form AdaNext. The repository becomes `adanext-os`: the owner renamed it on GitHub the same
  day (the old URL redirects). Binaries keep short names,
  as `adamap` does: `adad`, `ada-guest`. `docs/plan.md` keeps its original text and names, as the
  docs rule asks; everything else says AdaNext OS.
- **2026-10-13, three forms of one product.** AdaNext OS ships as an installed application (the
  Electron shell, as planned), as a web interface (`adad` serves the same React UI over HTTPS to
  browsers on the owner's own network, each person signed in as themselves), and later as a
  bootable system (an image that runs `adad` and the web interface: the plan's "bootable Linux
  distribution"). One UI and one coordinator; the shells differ only in how they reach it.
  Reason: the first second user works from another computer on the same network, and the
  bootable form is the web form preinstalled, so designing the web form now makes the later
  system a packaging task rather than a new product.
- **2026-10-13, one API for both shells.** `adad` speaks HTTP/1.1, with server-sent events for the
  event stream, on the per-user named pipe or owner-only Unix socket of M2.2 (Go serves HTTP on
  any listener; Electron's main process reaches a pipe through Node's `socketPath`), and the web
  form is the same server on a TLS listener. M2.2's framing changes from NDJSON to HTTP and SSE;
  the pipe and its permissions, the versioning, idempotency keys, expected revisions and
  reconnection from a sequence number stay. Reason: two framings of one request set would drift,
  and the renderer's narrow typed API (`docs/plan.md` section 2, desktop boundary) was designed
  for an untrusted renderer, which makes it the right surface for a browser too.
- **2026-10-13, people in the store.** M2.1 adds a `User` record and project membership, and an
  actor on `Task`, `Attempt`, `Review` and `PermissionDecision`; a permission prompt goes to the
  task's actor. The desktop form has one implicit local user. Reason: a column now is cheap and a
  migration later is not (`docs/plan.md` section 8 used the same argument for the concurrency
  cap), and M5 to M8 build on this schema.
- **2026-10-13, whose provider account runs a task.** Every AdaNext user has a credential profile:
  the engine runs with `CLAUDE_CONFIG_DIR`, `CODEX_HOME` and the other CLIs' equivalents under
  that user's directory in `adad`'s state, so each person signs the provider CLIs in once (the
  provider's own browser or device flow, relayed through the web interface) and their tasks run
  on their own plan. A task never runs on another user's login. The selection fails closed: an
  attempt whose actor has no profile, or whose sign-in the CLI reports invalid, is refused with no
  fallback to another login, and a continuation stays in the profile of the attempt it continues.
  Because the engine passes its environment on to the CLI (Harness `internal/agent/cli.go` at the
  pin), the launcher builds the environment explicitly, with nothing of `adad`'s own
  configuration or secrets in it, and the execution boundary must keep the other profiles and
  `adad`'s state out of a task's reach: which mechanism (a separate OS account per profile, or
  the VM executor of section 4) is decided and tested before M4b lets a second user run anything,
  since the plan already says a worktree alone is no protection against hostile code (section 4).
  Reason: the rule in Harness's durable-workers specification never to share the owner's account
  implicitly, and the subscriptions' terms; the plan already applies the same rule inside guests
  (section 4).
- **2026-10-13, reaching it from the network.** Loopback only, by default. The network listener is
  a setting: one interface address, TLS required (certificate and key together or neither, as
  Harness's server does), a name under the owner's domain (`home.adanext.si`, a DNS-only record
  on the private address) with a Let's Encrypt certificate from the DNS-01 challenge through a
  Cloudflare API token scoped to that zone's DNS, renewed by `adad`. The first web slice takes
  the certificate from files; the ACME client is the slice after. Accounts are local and created
  by the owner, never from the network; the credential scheme (passkeys, or a password with a
  memory-hard hash) is decided in the slice; sessions are cookies. Reason: the owner's rule that
  servers bind loopback unless asked; a certificate from a public CA spares every device a
  private CA, and DNS-01 is the challenge that works for a host nobody outside can reach.
- **2026-10-13, M4b Web access.** A milestone between M4 and M5: the TLS listener, accounts and
  sessions, per-user project visibility and permission routing, credential profiles, and a
  Playwright run from a second browser context. Lead model Sol at high effort (it is persistence
  and permissions), with an independent review. Its completion evidence is a real run from a
  second computer, not a second browser context alone: a browser on another machine reaching
  `https://home.adanext.si`, a separate local account, that user's own project and task on their
  own provider sign-in, a permission prompt answered by that user and invisible to the other, and
  reconnection after a dropped connection. Section 6's v1 gate gains a fifth lane for it, the web
  workflow from a second computer against a Windows host; an Ubuntu host joins when lane 4's host
  exists. The four desktop lanes stay. M4b completes before M5 completes; section 8's parallel
  policy, under which the M5 image factory and VMware spike may start from M3, is unchanged.
  Reason: the first second user is on the network now, and multi-user state is cheapest before
  M5 to M8 build on the store.
- **2026-10-13, adanext.si and public repositories.** The site distributes the product: downloads,
  documentation, later a sponsorship link. It hosts no AdaNext service, no accounts and no model
  calls; nothing here is for a hosted or many-tenant deployment, and Harness's `server/` work
  stays out of it. The repositories go public under MIT, like `harness` and `adanext-map`.
  With it: a LICENSE (M0.4, #12), and the owner's call on which machine details and local paths
  stay in `docs/plan.md` and this file. Branch protection on `main`, which GitHub Free denies a
  private repository, becomes available (owner action 6). The owner flipped the visibility the
  same day. Reason: the owner's decision of 2026-10-13, replacing "private" of 2026-10-11.
- **2026-10-13, CI on GitHub's runners.** The owner's rule for public repositories: they run on
  GitHub's runners, free for public repositories, never the lab runners (a stranger's pull
  request must not reach the owner's PC). So this repository has no scale set and no `CI_RUNNER`
  variable: pull requests run on `ubuntu-latest`, pushes to `main` on `ubuntu-latest` and
  `windows-latest` (#14; infra #61 removes the `lab-ada-os` scale set and lists the repository as
  GitHub-hosted). `docs/plan.md` section 8's runner gap and the CI notes above are superseded;
  the lab runner's limits no longer bound this repository's jobs.
- **2026-10-13, repositories.** `adanext-os` holds `adad`, the UI, the Electron shell,
  `ada-guest` and packaging, because the API and the UI change together and splitting them
  would mean releasing the UI as an artifact for `adad` to embed. `adanext-images` (VM templates,
  the image factory, later the bootable system) is created when M5 starts: another toolchain,
  large artifacts, its own cadence. The site is a repository of its own. In this repository the
  React app lives in `ui/`, loaded by the Electron shell and served by `adad`, from M2.4;
  `desktop/` keeps the Electron shell and its pins.
- **2026-10-13, amendment review.** The independent review of this amendment (Codex Sol, read-only,
  run `20261013-121541-eba24c`) found two blocking gaps, both fixed above: the credential profiles
  promised isolation without an enforceable boundary (now: selection fails closed, an explicit
  environment, a boundary mechanism decided and tested before a second user runs anything), and
  M4b's evidence could pass on one machine (now: a real run from a second computer, a fifth lane
  of the v1 gate). Its eight non-blocking findings are issues #3 to #10: identity and
  authorization semantics, the SSE cursor contract, the browser boundary of the shared UI, LAN
  session security, the provider sign-in relay and approval prompts, the Cloudflare token's blast
  radius and renewal, stopping a shared coordinator, and the images compatibility manifest.

- **2026-10-13, identity in the store (issue #3, part one).** An actor is a `users` row,
  always supplied by the caller from its authenticated context, never from request bodies. The
  desktop form will create one implicit local user when `adad` first opens; the web form's accounts
  come in M4b. A project has members with role owner or member, and every task, attempt, event and
  listing is reached only through membership of the task's project. Idempotency keys are per user.
  An attempt's actor is a member at creation, and a continuation keeps the actor of the attempt it
  continues. Who may cancel, review or approve, and what a revoked membership does to a pending
  permission prompt, are decided with the executor (M2.3) and review (M7) slices, where those
  records arrive.

- **2026-10-13, M2.2 in two slices.** M2.2 is split into M2.2a, `internal/ipc` with the
  single-coordinator lock (#25), and M2.2b, `cmd/adad` with the `/v1` API (#26), so each is
  reviewable on its own. M2.2a's choices: the Windows pipe through go-winio v0.6.2 (v0.6.3 since #38; first instance,
  remote clients rejected, owner and DACL the user's SID alone), and the Unix socket under the
  state directory rather than `$XDG_RUNTIME_DIR`, so that the lock and the socket cover the same
  coordinators.

- **2026-10-13, M2.3b execution policy, states and recovery.** Start names the backend and mode
  and may name a model and effort; the same transaction moves the task to preparing and records a
  pending attempt with its actor, policy, local executor, coordinator generation and engine hash.
  Migration 0004 adds the attempt mode and a coordinator generation row without changing earlier
  migrations. Preparing may fail when launch is refused or interrupted when the coordinator stops
  before acceptance. Any current project member may cancel; protocol v1 cannot deliver approval
  prompts, so prompts addressed to the task actor wait for a later engine protocol. An okay result
  leaves the task verifying, a completed cancel leaves it canceled, and other results or protocol,
  storage and artifact failures fail it. On startup the coordinator advances its generation and
  marks abandoned pending, launching and running attempts and tasks for recovery, including a
  cancellation whose process exit was not observed, with the old generation in an event; it never
  relaunches them. These choices make launch intent durable,
  distinguish an engine exit from accepted work, and prevent a stale coordinator from writing.
  CancelRequested may move to Interrupted: an unobserved cancel cannot be reported canceled because
  the plan requires the process tree to be confirmed stopped.

- **2026-10-14, review, acceptance and revoked membership (#3).** What M2.1, M2.2b and M2.3b
  settled stands: actors from the authenticated context, membership for listing
  and direct access, per-user idempotency keys and continuations, cancel by any member. Three
  roles are kept apart: the task's creator (`tasks.created_by`), an attempt's actor
  (`attempts.actor`, the user who started it and under whose provider sign-in it runs, recorded at
  start by M2.3b), and a reviewer (any current member who records findings); the project role
  owner is a membership role, not one of these. Any current member of the task's project may open
  its review package and record findings. Accepting a reviewed result, requesting a refinement and
  exporting the branch are allowed to the actor of the attempt that produced the result and to
  the project's members with role owner, to no one else: not the creator as such, not a reviewer
  as such. An acceptance binds the content hash and ownership generation (`docs/plan.md` section
  2), so one recorded against an older hash is refused. A permission prompt (#7's pre-launch
  decision now, an engine prompt from the first protocol with approvals) is answered by the
  attempt's actor alone; a project owner may deny it but never approve it on the actor's behalf.
  Artifacts read directly (by id, outside a review package) need the reader's current membership
  of the project of the attempt or task that references the artifact, checked on every read,
  so a revoked member's next read is refused; an artifact no record references is readable by no
  one through `/v1`. Removing a member, in one transaction, denies that user's pending prompts in
  the project with the reason "membership revoked", requests cancellation of every attempt in the
  project whose actor is that user with the reason "actor removed from the project", and leaves
  their later responses refused like any non-member's request. Removing a project's last owner is
  refused. Carried by M7 (review and acceptance), M4b (membership removal through the owner's
  account administration, pre-launch decisions) and the slice that pins an engine with approvals
  (engine prompts); the artifact read check lands with the first `/v1` artifact route. Tests:
  findings from a non-member refused; an acceptance, refinement or export by the creator or a
  reviewer who is neither the attempt's actor nor an owner refused; an acceptance against a stale
  content hash refused; a member removed while their attempt runs, which ends canceled with the
  reason; a member removed while a prompt is pending, the prompt denied and the late response
  refused; an owner's denial of another user's prompt accepted and an owner's approval refused;
  an artifact read by a member accepted, by a non-member refused, and by the same user after
  their removal refused; the last owner's removal refused. Reason: acceptance leads to
  integration, which is the starter's or the project owner's call, and an attempt runs on its
  actor's provider plan, so it must not outlive that actor's membership.

- **2026-10-14, SSE limits, cursors and the desktop client (#4).** M2.2b settled per-attempt
  sequences, `Last-Event-ID` over `?after=`, `id:` lines and a replay-to-live handoff with no gap
  or duplicate. The remainder: bytes are bounded as well as counts. Every byte limit below counts
  encoded bytes on the wire: an event as written, with its `id:`, `event:` and `data:` framing in
  the stream form and its JSON encoding in the JSON form, not the stored payload, which escaping
  and framing make larger. An encoded event is at most 256 KiB, matching the engine's bound on
  event text; the executor stores a payload whose encoded event would exceed it as an artifact
  at ingestion and the event carries its reference and size instead, so no stored event exceeds
  the cap. The stream reads the store in pages that end at 256 events or 1 MiB encoded,
  whichever comes first (one event always fits, being under the cap), and writes each
  page under a 10-second write deadline (`http.ResponseController`); a subscriber that misses it
  is disconnected and resumes from its cursor, so the server holds at most one page per
  subscriber and the store is the buffer. Across all streams and JSON reads the pages held at
  once share a 32 MiB budget (a byte-weighted semaphore). Capacity is reserved before a page is
  read from the store: a reader acquires the page maximum, 1 MiB, then reads and encodes, and
  releases what the encoded page did not use; it holds the rest until the page is written or the
  stream ends. A reader that cannot get its reservation waits without touching the store, and a
  stream that cannot get it within its write deadline is disconnected like a slow one. At most
  16 open streams per user and 128 in all; one more is answered 429 `too_many_streams` before any
  event. Every stream starts with `retry: 2000`. The JSON form returns one page by the same rule
  and the client asks again from the last sequence. A cursor that is not a non-negative integer
  stays 400 `bad_request`. A cursor above the attempt's last recorded sequence (a restored
  database, a confused client) is answered by form: the JSON form returns 409 `cursor_ahead`; the
  stream form, since `EventSource` cannot read a refused response's body and would retry the
  stale `Last-Event-ID` for ever, answers 200 with one message, `event: cursor_ahead` with a JSON
  body naming the last recorded sequence and no `id:` line, and then closes. A client receiving
  it closes its connection before any retry, discards its cursor and view, and opens a fresh
  stream from 0 without `Last-Event-ID` (the browser adapter a new `EventSource`, which sends none;
  the Node client a new request without the header). Events are
  not pruned in v1, so a gap in retained history cannot occur; when a retention policy arrives
  (M8), a cursor below the first retained sequence gets a `gap` event naming that sequence and
  then the events from there, never a silent jump. On shutdown `adad` ends every stream after the
  last complete event. Electron's main process reads SSE over the pipe or socket with its own
  parser (Node's `http` with `socketPath`; it has no `EventSource`), keeps the last `id:`, and
  reconnects with `Last-Event-ID` after 0.5 s doubling to 10 s, or after the server's `retry:`;
  when the pipe or socket is gone it follows M2.4's reconnect-or-start path. The renderer gets
  events through the bridge and keeps no cursor; the browser (M4b) uses `EventSource`, which sends
  `Last-Event-ID` itself, and handles `cursor_ahead` as above. Carried by M2.4, with the
  server-side limits in #30. Tests: a real Node client to Go over a Windows named pipe (the
  `windows-latest` leg) and a Linux socket; a subscriber that stops reading is disconnected within
  the deadline with the hub's subscriber count back to zero; the 17th stream of one user refused;
  a payload whose encoded event exceeds 256 KiB stored as an artifact with the event holding its
  reference, including one under 256 KiB raw that escaping takes over; a page cut at 1 MiB of
  encoded bytes before 256 events, including one whose payloads alone fit but whose framing does
  not; many slow streams together never holding more than the 32 MiB budget, the excess
  disconnected; with the budget exhausted, no store read started until a reservation is granted;
  a malformed cursor; `cursor_ahead` as 409 in the JSON form and
  as the closing event in the stream form, after which the Node client and, in a browser test, the
  `EventSource` adapter reopen from 0 without `Last-Event-ID` and do not retry the stale cursor;
  events appended while replay pages are read; `adad` killed and restarted during a replay longer
  than one page, after which the client holds every sequence exactly once. Expired cursors are
  tested when retention exists, since nothing expires before. Reason: a deadline and paged reads
  bound memory without dropping events, and the browser's reconnection works only through `id:`
  lines, which the desktop client then imitates.

- **2026-10-14, the shared UI's browser boundary (#5).** The React app in `ui/` talks only to an
  `AdaClient` interface that mirrors `/v1`, with two adapters: the preload bridge (desktop: the
  renderer calls typed methods, main forwards them to `adad` over the pipe or socket after
  validating the sender frame) and an HTTPS adapter (browser: same-origin `fetch` to `/v1` with the
  session cookie, `EventSource` for events). Authorization is always `adad`'s: the bridge forwards
  and refuses only malformed calls, and decides no permission. Import on the desktop keeps the
  native dialog in main, whose path goes to `adad` without passing through the renderer. Import in
  the browser is a server-side chooser and nothing else: `adad` lists the import roots the owner
  allowed on the coordinator host (a setting edited only from the desktop, each root granted to
  named users; none by default but the owner), browses the directories below a root, and imports
  a root id plus a relative path; `..`, absolute paths, and links or junctions leaving the root
  are refused with M3's import blockers. Importing from a git URL is not offered in M4b, in the
  browser or through `/v1`. A clone is a request the coordinator makes on a user's behalf, and
  git can connect where an address pin does not reach: another port in the URL, URL rewriting
  (`url.<base>.insteadOf`) and proxies from git configuration or the environment, submodules,
  Git LFS and filters fetching from other hosts, and IPv6 or other address forms a host check
  can miss. Git-URL import waits for a slice that controls every outbound fetch, and that slice
  must meet at least: HTTPS on port 443 only; git run with an isolated configuration (no system,
  global or repository config read, `GIT_CONFIG_NOSYSTEM`, an empty `HOME` and
  `GIT_CONFIG_GLOBAL`) and a cleared proxy environment; no submodules and no LFS or filter
  downloads (`protocol.allow=never` with `https` alone allowed, LFS and filters disabled);
  the host resolved by `adad` and the connection pinned to the checked address
  (`http.curloptResolve`), the check covering IPv4 and IPv6 and refusing loopback, link-local,
  unspecified, private (RFC 1918), unique-local (`fc00::/7`), CGNAT (`100.64.0.0/10`),
  IPv4-mapped and other embedded forms of these, and the coordinator's own addresses;
  redirects refused (`http.followRedirects=false`); no credentials in the URL; and a time and
  disk limit after which the process tree ends and the partial clone is removed. Each condition
  comes with its test then; `ssh`, `file` and private repositories wait further for per-user git
  credentials in the credential profile. Previews are served by
  `adad`'s preview listener, a reverse proxy to the managed preview process, on its own host name
  and port (`preview.home.adanext.si`, the listener's port plus one by default, a DNS-only record
  on the same private address, the certificate naming both hosts). The UI embeds a preview in an
  iframe with `sandbox="allow-scripts allow-same-origin allow-forms"` (its own origin, never Ada's;
  no top navigation, no popups escaping the sandbox) and a URL holding a ticket from `/v1`: random,
  single use, 60 seconds, bound to the user and the preview, issued to project members only and
  exchanged for a host-only `__Host-ada-preview` cookie that `/v1` never accepts. On every
  request through the preview listener, page loads, assets and the upgrade of a WebSocket alike,
  the proxy checks the cookie's user, that the cookie names this preview, and that user's
  current membership of the preview's project, read from the store at that request, not cached
  from the ticket; an open WebSocket is closed when its user's membership or session ends (the
  same hook that ends event streams, #6). Revoking membership therefore ends preview access at
  once. The two hosts
  are the same site, so `SameSite` does not separate them: the barrier is `/v1` sending no CORS
  headers, refusing any mutating request whose `Origin` is not Ada's (#6), and Ada's pages sending
  `frame-ancestors 'none'`. The desktop loads the same preview listener on loopback in a view
  with its own session partition and no preload. Carried by M2.4 (`AdaClient` and the desktop
  adapter), M4 (desktop previews) and M4b (the HTTPS adapter, the chooser, the preview host).
  Tests: no module outside the adapters touches `window.ada` or `fetch`; the component tests run
  against both adapters with one fake `adad`; an action `adad` refuses comes back as `adad`'s
  refusal through the bridge; browsing outside a granted root, through `..`, an absolute path or
  an escaping link or junction, and a root granted to another user, refused; the browser offering
  no git-URL import and `/v1` refusing an import by URL; from a preview page, reading `/v1`
  fails, a mutating request with the user's cookies is refused, framing an Ada page fails; a
  preview without a ticket, with a reused or
  expired one, or for a non-member refused; the preview cookie refused by `/v1`; a member
  removed while viewing a preview, after which their next page, asset
  and WebSocket upgrade are refused and an open WebSocket is closed; a cookie for one preview
  refused on another. Reason: a typed bridge is an interface, not authorization, so the one place
  that authorizes must be `adad` for both shells, and a browser can neither open a host dialog nor
  be trusted with a typed host path; a git clone is held to the checked address only once every
  fetch git can make is controlled, so until then the smaller safe option is no clone at all.

- **2026-10-14, LAN session security (#6).** The desktop form's implicit local user is the owner
  account: when web access is enabled the owner adds a credential to that same `users` row, so
  their projects and tasks carry over, and the desktop keeps reaching `adad` as that user through
  the pipe or socket, whose OS ownership is its authentication. As the 2026-10-13 entry says,
  accounts are created by the owner and never from the network: creating an account and issuing
  an enrollment code are desktop-channel operations only, and a network session, the owner's
  included, is refused both. Creation yields a one-time enrollment code (single use, 24 hours)
  that the new user enters on their own computer to register a credential. Without a session
  the TLS listener answers only the login, enrollment-with-code and static asset routes: being
  on the network grants nothing. Credentials: passkeys (WebAuthn, relying party
  `home.adanext.si`, user verification required, discoverable credentials) through a pinned
  WebAuthn library chosen by the
  dependency rule; a password is a fallback the owner enables per account, at least 12
  characters, hashed with Argon2id (`golang.org/x/crypto/argon2`, 64 MiB, 3 passes, 1 lane, a
  16-byte salt; at most two hashes computed at once; rehashed at login when the parameters rise),
  compared in constant time. Sessions: 32 random bytes in a `__Host-ada-session` cookie (Secure,
  HttpOnly, SameSite=Strict, Path=/), stored only as a SHA-256 hash in a `sessions` table added by
  a forward migration, with user, credential, creation, last use and address; idle expiry 8
  hours, absolute 7 days; login creates a new session with a new token, and a token presented
  from before login is never promoted. Revocation is deleting the row: the user's own sessions
  from their account page, anyone's by the owner. A role change (in any project), a credential
  added, removed or changed, and an account disabled or removed each delete, in the same
  transaction, every session of that account, not only the one in use, and close that account's
  open event streams and preview WebSockets; the user signs in again. An open event stream also
  rechecks its session at each page and heartbeat and ends when it is gone. CSRF: every mutating
  request must carry an `Origin` equal to the configured Ada origin (missing, `null` and foreign
  origins refused) and a JSON content type; GET never mutates; the `Host` header must be the
  configured name, which also refuses DNS rebinding.
  Throttling: per account, after 5 failures a delay that doubles from 1 second to 15 minutes, with
  no permanent lockout; per address, 20 failures in 10 minutes block that address for 15 minutes;
  counters in memory, bounded to 10,000 addresses. Recovery: from the desktop only (the local
  channel), the owner enrolls a new credential for themselves or any account and clears its
  throttling; there is no email or network recovery. Carried by M4b. Tests: the issue's four (two
  separate computers in the M4b evidence; session isolation and revocation, including an open
  stream; cross-origin mutations rejected, with missing, `null`, foreign and preview origins; a
  permission response from the wrong user refused, through #7's pre-launch decisions); and
  rotation (a pre-login token refused after login); a role change, a credential change and an
  account disabled each ending all of that account's sessions on two browsers at once, with
  their open streams closed; idle and absolute
  expiry and both throttles on a fake clock, a wrong `Host` refused, enrollment codes single use
  and expiring, account creation and code issuance refused to every network session including a
  freshly authenticated owner's, the stored hash and token
  never equal to their inputs. Reason: passkeys leave nothing reusable to steal on the LAN, the
  password fallback covers devices without one, and server-side sessions make revocation
  immediate; the owner's desktop is the root of trust because it is the one channel the network
  cannot reach.

- **2026-10-14, provider sign-in relay and approvals (#7).** The relay runs a provider CLI's own
  sign-in only where it needs no callback to the coordinator's loopback: a device code, or an
  authorization code the user copies from the provider's page into Ada, which passes it to the
  CLI's input. `adad` starts the CLI's sign-in command (the executable the launcher would give
  the engine) with the user's credential-profile environment, built explicitly as the 2026-10-13
  profile entry says, and parses its output with a per-CLI, per-version extractor. Only
  allow-listed fields reach the browser: the verification URL (checked against the provider's
  known sign-in hosts), the user code (checked against the provider's code format) and the
  expiry; the CLI's raw output never does. These go only to the session that started the job. A
  sign-in job is bound to that user and session: no other session can see, answer or cancel it;
  one job per user and provider at a time; 15 minutes, then the process tree ends. Success is the
  CLI's own status command reporting the profile signed in. The raw output is held in memory for
  the extractor and dropped with the job; it is not persisted, and neither it nor the extracted
  fields go to logs, events, artifacts or the store (an extractor failure is logged as the
  provider, the CLI version and "unrecognised sign-in output", nothing more). A provider whose
  CLI offers only a loopback callback is not relayed; its sign-in is done in the desktop shell
  on the coordinator host until Harness supports a relay. Which CLIs qualify
  is checked live per CLI version in the M4b slice and recorded with the date. Approvals: the
  pinned protocol advertises `approvals: false` and rejects mode `ask`, so Ada never describes
  any of its decisions as intercepting a CLI's tool approvals and offers `ask` only when the
  engine's handshake advertises approvals, which needs a Harness protocol version and a new
  engine pin, each its own decision. Until then the permission prompts of the M4b evidence are
  Ada's own decisions before launch (`PermissionDecision`, `docs/plan.md` section 2), held by a
  scheduler gate. The scheduler, #9's queue, is the only launch path in M4b: it replaces the
  direct launch after a start, so every attempt, needing a decision or not, launches through the
  same claim. The claim stays M2.3b's atomic claim-once update of `pending` to `launching`,
  extended with the decision check in the same transaction: an attempt moves from `pending` to
  `launching` only if no decision is required for it (its scope, judged at the claim against the
  project's current default, does not exceed it), or a matching, unexpired allow decision exists.
  A decision binds the task revision, the source snapshot's content identity, the exact
  permitted scope (backend, mode, network access and workspace), the permission policy's version
  and the coordinator's ownership generation (`docs/plan.md` section 2); it matches only while
  all five still equal the attempt's, and any change to a binding (a task edited, a new
  snapshot, another scope, a changed policy) requires a fresh decision, never a reuse of the old
  one. A restart never revives a decision or its attempt: recovery (M2.3b) moves an abandoned
  pending attempt to `recovery_required`, and work continues only as a new attempt of the new
  generation with a new decision. A decision expires 24 hours after it is made. A forward
  migration in the M4b slice adds
  `permission_decisions`: the attempt, the five bindings, the decision (allow or deny), the
  deciding user, the time, the expiry and the request's idempotency key. A start whose scope
  exceeds the project's default (a write mode or network access) records the attempt `pending` as
  M2.3b does and marks it as needing a decision; in the queue such an attempt keeps its place but
  is passed over until decided, so it never holds up other users' work, and no process starts
  before approval. `POST /v1/attempts/{id}/decision` takes the decision and an
  `Idempotency-Key` (the
  same key and body return the first result, a different body under it is refused); allow and
  deny are accepted from the attempt's actor alone, and a project owner may deny but not allow,
  as #3 says; anyone else, and any decision on an attempt no longer pending, is refused. A deny
  closes the attempt canceled with the reason "permission denied". Carried by M4b. Tests:
  a provider sign-in completed from the remote computer for each relayed provider (M4b
  evidence); a missing or invalid selected sign-in refuses execution with no fallback; a fake CLI
  whose output carries a secret marker beside the URL and code, after which the marker appears
  in nothing the browser receives and in no log, event, artifact or database row, while the
  allow-listed fields arrive; output the extractor does not recognise refused with no output
  forwarded; a sign-in job viewed, answered or cancelled from another session refused; a
  loopback-only provider not offered in the browser; mode `ask` refused while the handshake says
  `approvals: false`; an attempt needing a decision never launched (the fake engine never
  started) until its actor allows it, then launched once; after an allow, a changed task
  revision, a new source snapshot, a changed backend, mode, network access or workspace, and a
  changed policy version each leaving the attempt unlaunched until a fresh decision; a restart
  with an allowed but unlaunched attempt sending it to `recovery_required`, never launched, and a
  new attempt of the new generation needing its own decision; an expired
  allow not launching on a fake clock; an attempt needing no decision launched through the same
  claim, with no other code path moving an attempt to `launching`; two claims racing on one
  attempt, one wins; a decision from another member refused, an owner's allow
  refused and an owner's deny accepted; a repeated request with the same key returning the first
  result; a decision on a launched or closed attempt refused.
  Reason: a callback to `localhost` lands on the wrong computer, and binding the job to its
  session is what keeps one user's sign-in out of another's profile.

- **2026-10-14, Cloudflare token and certificate renewal (#8).** The token: `Zone > DNS > Edit` on
  `adanext.si` alone, the narrowest scope Cloudflare offers (it has no per-record tokens, and a
  separate zone for the challenge would cost a second domain). It lives in a file in `adad`'s
  configuration directory, owner-only (0600 on Unix, a DACL with the user's SID alone on Windows,
  as the store's files), which `adad` refuses to use when anyone else can read it; never in a
  repository, the store, the engine's environment, logs or error text (the client strips the
  `Authorization` header from every error). `adad`'s DNS client only lists, creates and deletes TXT
  records named `_acme-challenge.<configured host>`, checked before every call; the residual risk,
  that a stolen file could change the zone, is accepted and bounded by the owner setting an expiry
  on the token. Rotation is the owner's: a new token replaces the file from the desktop settings,
  `adad` reads it at the next issuance, and the owner revokes the old one at Cloudflare. Renewal
  starts 30 days before expiry, or at half the lifetime for certificates shorter than 60 days,
  whichever comes first; a failure retries with backoff from 1 hour doubling to 24 hours, within
  Let's Encrypt's rate limits. Each failed attempt is shown to the owner when it happens (a
  notice on the desktop and on the owner's web session, with the time, the step that failed and
  the next retry), and from 14 days before expiry the warning stays on screen until a renewal
  succeeds. The
  old certificate is served until it expires; after that the TLS listener refuses handshakes
  rather than serve an expired certificate, and the desktop channel, unaffected, is where the
  owner repairs it. Missing or mismatched files (the first slice, from files) leave the TLS
  listener off with the reason shown on the desktop; never plain HTTP, never a self-signed
  fallback. Replacement: each issued pair is written, synced, into its own directory, checked
  (key matches, chain parses, not expired), and then a pointer file is replaced by rename; in
  memory, `GetCertificate` reads an atomic pointer swapped after the same checks, so new
  handshakes get the new pair and open connections keep theirs. At start `adad` loads the pair the
  pointer names, or the previous pair while it is still valid. Challenge cleanup survives a
  crash: before calling Cloudflare, `adad` records the challenge intent (the record name, the
  exact TXT value and the ACME order) durably in its store; after the create call it adds the
  record id. The record is deleted after each validation, successful or not, and the intent is
  closed only once the deletion is confirmed: the delete call succeeds or answers not found, or a
  listing shows no record with the intent's value. While listing or deleting fails, the intent
  stays open and cleanup retries on its own with backoff from 1 minute doubling to 1 hour until
  the deletion is confirmed, independent of the next issuance, which neither waits for it nor
  stands in for it. At start, and before each new challenge, `adad` also reconciles: for every
  open intent it
  lists the TXT records at `_acme-challenge.<configured host>` and deletes those whose value
  equals a recorded intent's value, whether or not their id was recorded, and no others; a record
  with a value no intent holds is left alone and reported to the owner. Some home resolvers and
  routers drop public answers holding private addresses (DNS rebinding protection); the setup
  page then
  directs the owner to a local entry for `home.adanext.si` and `preview.home.adanext.si` in the
  router's local DNS or each computer's hosts file, which keeps the certificate valid. Carried by
  M4b's DNS-01 slice (files first, as decided on 2026-10-13). Tests: missing, mismatched and
  expired certificate files; renewal failure and its retries on a fake clock, each failure
  notified to the owner when it happens and not only within 14 days of expiry; a restart at each
  step of the replacement, ending on a complete pair; a connection open across a renewal keeping
  its certificate while a new one gets the new pair; the challenge record deleted after success,
  after failure and at restart; a crash after the create call and before the record id is
  recorded, after which the restart deletes that record by its value; a fake Cloudflare whose
  listing and then deletion fail, after which the intent stays open and cleanup retries on a
  fake clock with no issuance due, closing the intent only after a confirmed deletion; a TXT
  record at the
  challenge name with a value no intent holds left in place; a fake Cloudflare API that fails the
  test on any call other than the challenge TXT record; the token absent from logs and errors; a
  token file readable by
  others refused. The ACME side runs against a fake ACME server, never Let's Encrypt in tests.
  Reason: zone scope is the narrowest the provider allows, so the client's own limits and the
  token's expiry carry the rest; refusing TLS after expiry is visible and safe, an expired
  certificate teaches users to click through warnings.

- **2026-10-14, stopping a shared coordinator and queueing (#9).** Only the owner account may
  stop the coordinator: the coordinator's owner, the desktop's implicit local user (#6), which is
  distinct from the owner role a member holds in a project. "Quit Ada and stop work" is offered in
  the desktop shell, which only the owner account runs; in the browser, other users get "Leave",
  which signs out of the page and stops nothing.
  When anyone else's work is affected, the owner first sees how many running and queued tasks
  of other users will be cancelled. Stopping cancels every running attempt through M2.3b's
  cancel path and every queued one, each with an event and a recorded reason "coordinator stopped
  by the owner", which affected users see on the task when they next load it or as the last event
  of an open stream; an attempt whose exit is not confirmed within the stop budget goes to
  recovery as M2.3b decided. Host logout and reboot keep recovery semantics (`docs/plan.md`
  section 2). Queueing keeps the recorded limits: the concurrency cap stays one and one writer per
  workspace. Starting a task while another attempt is launching or running, from any user, moves
  it to `preparing` with a pending attempt, as M2.3b already records; pending attempts launch one
  at a time in order of creation across all users, and the snapshot is revalidated at launch,
  not at queueing. A user may have at most 3 queued attempts; a fourth start is refused with
  `queue_full`. The UI shows a queued task's position. A queued task is withdrawn by cancelling it:
  the store gains a `preparing → canceled` edge, allowed only in the transaction that closes the
  task's attempt as canceled while it is still `pending` (a forward migration if the attempt's
  states need it); an attempt already launching follows the running cancel path once the engine
  accepts it, or ends failed or interrupted as M2.3b decided. Any member may cancel a queued task,
  as for a running one. A queued attempt left by a crash is marked for recovery, never relaunched,
  as M2.3b decided. Carried by M2.4 (the queue, the new edge, "Quit" with its reason) and M4b
  (the owner-only stop, "Leave", the notice to other users). Tests: two tasks started at once, the
  second queued and launched only after the first ends; FIFO order across two users; the fourth
  queued start refused; a queued task cancelled with no process started; a cancel racing the
  launch ends either canceled before launch or through the running path, never both; `preparing →
  canceled` refused once the attempt left `pending`; "Quit" cancels running and queued tasks with
  the reason visible to their actors; a stop request from any other account refused, a project
  owner's included; "Leave"
  leaves running work untouched. Reason: one user's quit ending another's work must be the owner's
  explicit act, and a FIFO queue in `preparing` reuses the pending attempt M2.3b already records
  instead of adding a state.

- **2026-10-14, adanext-images compatibility manifest (#10).** The manifest lives in
  `adanext-images` as one JSON file per image revision, `manifests/<image-version>.json`,
  immutable once added. It holds `manifest_version` (1), the image name and version; the source
  commit, the `adanext-images` commit the image was built from, which comes before the commit
  that adds the manifest (a commit cannot name itself); the exact built artifact Ada is given,
  named by its file (the exported VM disk, `<image>-<version>.vmdk`, or an OVA,
  `<image>-<version>.ova`, whichever M5's slice exports) with that file's SHA-256; the
  `adanext-os` commit of the
  `ada-guest` it contains with that binary's SHA-256, the guest protocol versions `ada-guest`
  speaks, the Harness revision and binary SHA-256 inside the guest, the minimum `adad` version, the
  base system (Ubuntu 24.04 and its build date), the Packer and plugin versions, and the
  toolchains with exact versions (Git, Go, Node). The image takes `hrn` built by
  `scripts/build-engine.sh` at the pinned revision and `ada-guest` built from the named
  `adanext-os` commit, both built outside the image and copied in, so no toolchain inside the
  guest produces a binary Ada depends on. The toolchain versions are therefore inventory:
  recorded in the manifest from what the build finds in the artifact, shown in `adad`'s
  diagnostics, and never
  a reason to refuse an image in M5. If a later image builds `hrn` or `ada-guest` inside the
  guest, the Go toolchain becomes a gate, decided then. `adad` computes the SHA-256 of the
  artifact file it is given and refuses an image without a manifest, with an unknown
  `manifest_version`, whose artifact hash differs from the manifest's, whose guest protocol it
  does not speak,
  whose Harness revision differs from its own `engine/engine.json`, or whose minimum version it
  does not meet, each with its own reason, before any VM is created from it. In `adanext-images`,
  a pull request that changes an image changes its source; once merged, CI builds the artifact
  from that source commit, hashes those bytes, and inspects the same bytes (the exported disk
  opened read-only, never a rebuild or the build VM): it reads `ada-guest` and `hrn` from the
  artifact's filesystem and fails unless their SHA-256 equal those of the binaries built outside
  the image from the named `adanext-os` commit and the pinned Harness revision, asks `ada-guest`
  and `hrn` for their protocol versions and revision and fails on a mismatch, and records the
  toolchain versions it finds, so a manifest never claims a binary its artifact does not contain.
  It then writes the manifest with the source commit, the artifact's name and hash and what it
  inspected, adds it in a pull request of its own, and publishes exactly the bytes it hashed and
  inspected, checking their hash again at upload. CI on the manifest's pull request validates
  the schema, that the source commit is an ancestor of the manifest's commit, that the
  `adanext-os` commit exists, and that its `engine/engine.json` names the manifest's Harness
  revision. A pull request in
  `adanext-os` that changes the guest protocol, the engine pin or the minimum image it accepts
  links the `adanext-images` pull request
  that publishes a matching manifest; `adad`'s refusal of non-matching images is what keeps the
  pair honest if one lands first. Carried by M5. Tests: an image without a manifest, with an
  unknown manifest version, an artifact changed by one byte after the manifest was written, an
  unsupported protocol, another Harness revision and a minimum above `adad`'s version, each
  refused with its reason; a matching image accepted; the `adanext-images` CI check failing a
  manifest whose Harness revision differs from the named `adanext-os` commit's pin, and one whose
  source commit is not an ancestor of the manifest's commit; against a built artifact, the
  build check failing when `ada-guest` or `hrn` inside it is replaced by another binary, when a
  guest protocol or revision differs, and passing on the unchanged artifact; the publish step
  refusing a file whose hash differs from the inspected one; an image accepted by `adad` with
  the manifest's toolchain versions shown in its diagnostics. Reason: the guest and the
  coordinator must run the
  same engine protocol, and a manifest checked on both sides turns a silent mismatch into a
  refusal before launch.

- **2026-10-14, successful result with slow engine exit: a proposal awaiting the owner.** Issue
  #39 item 3 leaves this to the owner, and no confirmation exists yet. What the branch does until
  then: an `ok` result followed by a forced termination (a kill for a slow exit, or a cancel or
  a Stop the engine does not answer by exiting within the grace period) moves the task
  `running` → `interrupted` → `recovery_required`, with the stored result kept and a `recovery`
  event saying the engine had to be killed after its result. A cancel or a Stop after the result
  that the engine answers by exiting naturally before the kill goes through `finish`, which ends
  the task `canceled` (the cancel request was recorded) with the result kept. Reason: an
  unobserved or forced end must be reconciled before the stored result is trusted. Cost: a
  `recovery_required` task has no way out until a reconcile flow exists, so the stored result
  cannot be accepted yet. Owner action 12 below.

- **2026-10-15, M2.4a queue.** The Go half of M2.4 (#64) lands what the #9 decision carried, and
  settles what it left open. No migration: the attempt states have no CHECK constraint and
  `canceled` is already a task state, so `preparing → canceled` is an edge in the store's table,
  which `transition` admits only when the task's newest attempt is already closed as `canceled`;
  `Tx.CancelQueued` does both in one transaction while the attempt is still `pending` and
  returns `ErrAttemptLaunched` otherwise, writing nothing. The launch claim (`pending` →
  `launching` under the ownership generation) and that withdrawal are two updates of the same
  attempt row in SQLite's single writer, which is what serialises a cancel against a launch.
  The queue is the set of `pending` attempts in row-id order, which is creation order: attempts
  are inserted under SQLite's single writer and never deleted, and the `started` text cannot be
  sorted (RFC3339Nano drops trailing zeros, so `...00.12Z` sorts after `...00.123Z`); the
  executor launches from it (`NextPendingAttempt`) one at a time, skipping a project with an
  attempt active (one writer per workspace) once the cap is above one. The cap is
  `executor.Config.Concurrency`, set by `adad -concurrency` (default 1, the plan's section 8
  default); it is a flag, not a stored setting, until settings exist. The per-user limit of 3
  counts the user's `pending` attempts, so one about to launch counts until the claim; a
  withdrawn attempt frees its place. The position `GET /v1/tasks/{id}` reports as
  `queue_position` is 1-based across all users, present only while the task is `preparing` with
  a `pending` attempt, and read after the task so a launched task never shows one. A withdrawal
  and the owner's stop record their reason as a `cancel` event on the attempt (`{"reason":
  "withdrawn by <user>"}` or `"coordinator stopped by the owner"`), which is what the actor sees
  on the attempt's stream or the task's events; the stop writes it before the executor acts, so
  for a running attempt the engine's own `result` event follows it. The stop endpoint is
  `POST /v1/coordinator/stop`, an empty body with an `Idempotency-Key` and no `If-Match` (nothing
  has a revision), answered `202` with `{"running", "queued", "reason"}` counting what it ended;
  any account but the coordinator's owner (`local`, the implicit desktop user, as `api.
  Execution.Owner`) gets `403 forbidden`, a project owner included. In one idempotent
  transaction `Tx.StopWork` withdraws every queued attempt, puts the reason on every launching
  or running one and moves each running task to `cancel_requested` (a cancel its actor already
  requested stays as it is), so a result the engine returns before the executor acts cannot end
  the task ok; a launching attempt's task is still `preparing`, and the executor's accept, which
  moves it to `running`, moves it on to `cancel_requested` in the same transaction when a cancel
  is on record. Start admission is held closed from before the stop's transaction until the
  executor has been told (a lock and a stopping flag in the API handler, never held with the
  executor's own lock), so no start commits in that window and every later one is refused
  `503 shutting_down`; a replayed stop answers from the idempotency cache and tells the
  coordinator nothing, so after a restart the old key cannot stop the new coordinator. Then
  `adad` stops launching, cancels the running attempts through M2.3b's cancel path, drains the
  hub (the stop wakes the affected attempts' streams, and every open stream sends what is
  committed and ends, within the write deadline, before the HTTP shutdown closes the hub) so an
  open stream receives the committed reason before it closes (a running attempt may still append
  its result after it), and ends its serve loop as a signal would,
  so an attempt that does not exit within the stop budget reaches recovery as before. The
  signal path is unchanged: no reason is recorded, and a queued attempt it leaves is marked for
  recovery at the next start, which now records `attempt_state` in its `recovery` event. Not in
  this slice: the stop's preview of other users' affected work and the notice they see (M4b),
  and the UI (M2.4b). Reason: the pending attempt M2.3b already records is the queue, so no
  state, column or migration was needed, and the one row the launch and the cancel both update
  is the simplest serialisation that holds across coordinators.

- **2026-10-16, M3 in four slices, and reading a repository without running it.** M3 is
  `docs/backlog.md`'s M3.1 safe git and inspection, M3.2 import and snapshots, M3.3 managed clone
  and task workspaces, and M3.4 drift and launch revalidation, taken one at a time in that order,
  since each touches the schema or the API. No git process ever uses the original's git
  directory as its repository. Its config can name commands (clean and smudge filters, fsmonitor,
  textconv, an ssh command), and `git status` alone can run clean filters and fsmonitor, so
  "inspect without executing repository code" cannot hold if git reads that config. Inspection
  instead reads the layout and the index in Go and builds a mirror git directory under Ada's
  state: a config Ada writes, copies of HEAD, the refs, `shallow` and the index, and the
  original's objects reached read-only through `objects/info/alternates`. Git runs with that
  mirror as its git directory and the original as its work tree, with system and global config
  off, hooks pointed at an empty directory and submodules ignored, so filter and diff drivers
  named in `.gitattributes` are undefined, nothing runs, and no child git starts inside a
  submodule. The mirror's config is not empty: an allow-list of data-only keys (`core.filemode`,
  `core.autocrlf`, `core.ignorecase` and the like) is copied from the repository, global and
  system config, with the excludes and attributes files, because without them status and diffs
  are wrong on Windows (every executable a mode change, every CRLF file a whole rewrite). The
  Ada-owned clone is made from the mirror, never from the original
  (`git clone --bare --no-local --no-hardlinks --template=`, with `GIT_NO_LAZY_FETCH=1` and
  `transfer.bundleURI=false`, the file protocol allowed for that call alone), and later imports
  rebuild the mirror and fetch from it. Upload-pack therefore reads only Ada's config, and
  pack-objects copies the objects into the clone's own pack, so the clone borrows no objects and
  keeps none of the original's settings. Git older than 2.45.1 is refused at start-up, so
  `GIT_NO_LAZY_FETCH` and the fixes for CVE-2024-32004 and CVE-2024-32465 are always present.
  Amended in M3.1: the floor is the first release of each maintained line carrying the May 2024
  clone fixes (2.39.4, 2.40.2, 2.41.1, 2.42.2, 2.43.4, 2.44.1, 2.45.1). It accepts upstream
  maintenance releases only: a distribution backport that reports an older version number
  (Ubuntu 24.04's patched 2.43.0) is refused. `core.longpaths` joined the mirror's data-only keys
  for Windows paths over 260 characters.
  Two amendments to `docs/plan.md` section 3, Import: v1 blocks every submodule (the plan said
  "unresolved submodules") and every Git LFS path (the plan said "missing LFS objects") until a
  later milestone supports them (not yet in the backlog), because supporting them means running
  or reimplementing their transports; and sparse checkout is blocked in every form (the plan said
  "unsupported sparse-checkout cases"). Reason: a blocker the user can see is better than an
  import that quietly runs a transport or reads a partial work tree. M3.1 also blocks what a
  snapshot cannot represent: `core.bare` or `core.worktree` set, a partial clone, and a merge,
  rebase, cherry-pick, revert or bisect in progress or unmerged entries, and assume-unchanged
  entries (git skips those files, so their edits would not show). Of section 3's
  "existing Ada tasks and verifiable Harness history", M3.2's import lists the existing Ada tasks
  for the source; Harness history is deferred to M6.

- **2026-10-18, editor integration: VS Code first, JetBrains later.** The owner asked for Ada
  inside an editor and chose VS Code first, then JetBrains. It needs no new design: `adad` is
  already a local service with a versioned API on a per-user endpoint, and the #5 decision put
  the UI behind `AdaClient`, so a VS Code extension is one more client and its webview a third
  adapter. The extension's Node side holds the token, as Electron's main process does, and the
  webview gets typed calls only. Ada still never touches the user's checkout: the editor shows
  and reviews Ada's results, and the user brings a branch in. The desktop app stays, since it
  runs Ada with no editor open and owns "Quit Ada and stop work"; the extension starts `adad`
  if needed but never stops it, and closing VS Code leaves it running. It lands as M4c, after M4,
  because before M4 there is no real workflow, diff or review to show; the branch hand-off joins
  M7. JetBrains (Kotlin, its own pipe or socket client and handshake) is a later slice.

- **2026-10-19, M3.3 managed clone and task workspaces.** Points the backlog entry left open.
  A task binds to a snapshot when it is created (`POST /v1/tasks` takes an optional `snapshot`,
  one of the project's, else 404) and keeps it; migration 0006 adds the nullable
  `tasks.snapshot` and the `workspaces` table. Starting a task of an imported project with no
  snapshot answers 409 `snapshot_required`, and one whose snapshot was taken on an unborn branch
  409 `unborn_base`; a project with no source (only test seeds) keeps the scratch directory. The
  clone is made on the first start that needs it, not at import, and every start fetches, each
  from a freshly built mirror under a per-project lock. The mirror records the original's HEAD
  commit as `refs/ada/head` and the snapshot's base as `refs/ada/base`, the latter written only
  when the mirror has that commit (an original that has pruned it would make the fetch fail; the
  clone may still hold it through an earlier task's branch, else Prepare names it missing), so a
  detached or since-moved base reaches the clone (#79). The fetch runs with `--prune` and never
  takes or prunes the names `ada` and `ada/*`, which stay Ada's: a fresh clone deletes the
  original's branches of those names. The match ignores case (a branch whose first component is
  `ada` in any case, so `Ada` and `ADA/x` but not `adam`, `ada-x` or `feature/ada`), since on
  NTFS and APFS a user's `Ada` shares a file or directory with Ada's `ada/<task>` and would make
  every later fetch in the project fail. Before a fetch, lock files a killed clone or fetch left are
  removed, except under `refs/heads/ada/`, which only engines write; the limit is an engine whose
  exit nobody confirmed (`recovery_required`) still running git, whose `packed-refs.lock` can be
  removed. The clone has `gc.auto=0` and `maintenance.auto=false`, and fetches with
  `--update-shallow` so a shallow original's new shallow roots arrive. The workspace is prepared
  after the launch claim and before the engine starts; a cancel during preparation ends the
  attempt `ended_failed` and a coordinator stop ends it `recovery_required`; the engine never
  starts. Under `core.autocrlf=true` a file stored with LF is checked out with CRLF in Ada's
  worktree (git's own checkout; status stays clean). The manifest's policy is the attempt's
  mode. Untracked files are created through a parent-directory handle
  per component that never follows a link (`openat` with `O_NOFOLLOW`, or `NtCreateFile` with
  `FILE_OPEN_REPARSE_POINT` relative to the parent's handle). Just before the engine starts the
  executor compares the workspace row with the attempt's identity, the row with its hash, and
  the copy in the worktree's git directory with the row, and the worktree's branch and HEAD with
  the manifest's branch and prepared head, which the row's hash binds; any difference, or a
  missing worktree, moves the attempt to `recovery_required` with a recovery event naming it,
  and nothing is rebuilt. Worktrees and task branches are never removed in M3.3; M7 exports and removes them.

- **2026-10-19, M3.4 drift and launch revalidation.** Points the backlog entry left open. A
  snapshot recorded neither its branch nor what each path looked like, only the fingerprint's
  single hash, so drift could not tell which paths changed or which untracked files are new.
  Migration 0007 adds `source_snapshots.branch` (empty when detached) and `snapshot_paths`: for
  each changed or untracked path, its part of the fingerprint (its index entries without stat
  data and its state on disk, hashed apart from the rest), a flag for untracked, taken from the
  capture's first inspection. A snapshot from before 0007 (NULL branch) answers drift with 409
  `snapshot_outdated`; take a new one. `GET /v1/projects/{id}/drift` reads the newest snapshot
  (by insertion order) for a member and answers, in this order, 404 for a non-member, 409
  `no_source`, 409 `no_snapshot`, 409 `snapshot_outdated`, 503 `git_unavailable`; it takes no
  lock of its own, as inspect takes none. When the path now holds another repository (another
  path or git common directory than the imported one) it answers 409 `source_changed`, as a
  snapshot does; with no repository left there, the `not_git_repository` blocker says so. The
  kinds, each apart: `new_commits` are those on the snapshot's branch (on HEAD when the snapshot
  was detached or the branch is gone) that the base does not reach, newest first, at most 100
  listed with `new_commit_count` the total, and none when the original no longer has the base;
  the walk starts from the HEAD commit already read when the branch is the one checked out, so
  `head` and `new_commits` agree; `head_moved` when HEAD is another commit;
  `branch_changed` (with `branch` and `detached`) when the checked-out branch differs, both only
  when HEAD was read; `untracked` the untracked paths the snapshot did not have; `changed` every
  other path whose entry differs, which includes a staged or unstaged change made or undone and
  an untracked file edited or removed; each of the two lists at most 100 paths, as a blocker
  does, with `changed_count` and `untracked_count` the totals; `blockers` every blocker the
  inspection finds, since a snapshot never has one, and a blocker that stops the inspection
  leaves HEAD, the commits and the paths unread. Ignored files are outside the comparison, as
  they are outside the fingerprint. `snapshot_paths` keeps every changed or untracked path
  uncapped, unselected untracked files included, since drift needs each one to tell a new path
  from an old one. The cost: one permanent row per such path per snapshot, so a repository with
  an unignored `node_modules` stores hundreds of thousands of rows a snapshot, and drift holds
  them in memory, as inspect already holds the same paths; capping or expiring them is the
  owner's decision. The workspace
  manifest's version 2 adds the task's revision and the attempt's ownership generation (two
  nullable `workspaces` columns; a version 1 row reads them as -1 and is refused). The revision
  stays put from the start through the launch (a cancel of a launching attempt is handed to the
  executor without a transition), so a moved revision means the manifest is stale. A snapshot
  artifact that is missing or no longer holds its recorded size and hash now moves the attempt
  to `recovery_required` with the reason `snapshot artifact mismatch` (M3.3 ended it
  `ended_failed`): on a first preparation every artifact is read and checked before any of it is
  applied, and just before the engine starts, after the manifest check, every artifact is read
  again.
- **2026-10-19, the engine's environment, and the executor points of #58.** The owner's decision:
  the engine's environment is an allow-list that grows by exactly what the real claude and codex
  CLIs need to find the owner's sign-ins and tools, nothing of `adad`'s own and no provider API
  keys. Besides `PATH`, `SystemRoot`, `WINDIR`, `ComSpec` and `PATHEXT`: on Windows `USERPROFILE`,
  `HOMEDRIVE`, `HOMEPATH`, `APPDATA`, `LOCALAPPDATA`, `TEMP`, `TMP`, `USERNAME`, and the standard
  system variables the CLIs' tools (PowerShell, Git, vswhere) look for, none of them secret:
  `ProgramFiles`, `ProgramFiles(x86)`, `ProgramW6432`, `CommonProgramFiles`,
  `CommonProgramFiles(x86)`, `CommonProgramW6432`, `ProgramData`, `ALLUSERSPROFILE`, `SystemDrive`,
  `PUBLIC`, `OS`, `PROCESSOR_ARCHITECTURE`, `NUMBER_OF_PROCESSORS`, `COMPUTERNAME`, `PSModulePath`;
  on Unix `HOME`,
  `USER`, `LOGNAME`, `TMPDIR`, `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`,
  `XDG_CACHE_HOME`, `XDG_RUNTIME_DIR`; on both `LANG`, `LC_ALL`, `LC_CTYPE`, and `CLAUDE_CONFIG_DIR`
  and `CODEX_HOME` when set (the credential profiles of the 2026-10-13 entry). Never passed, even
  when set: `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `OPENAI_API_KEY`, any `*_API_KEY` or
  `*_TOKEN`, and any `ADANEXT_*` or `ADA_*` variable; the executor checks that rule on top of the
  list. `HRN_HOME` stays per attempt, and Ada always names the backend, so `hrn` never falls back to
  its `api` backend. Reason: the real CLIs look for their sign-ins and configuration under the
  user's home and these directories, which the earlier list left out. Only the fake engine has run
  with this list so far: the live check with the real claude and codex CLIs happens at M4's first
  real run, and that run is the evidence for this list. The rest of #58: the preparing
  deadline is `adad -preparing-deadline` (default 2m, positive only). The event kinds, and the old
  names M2.3b databases keep (documented, not migrated), are listed in the API notes
  (`internal/api/doc.go`). The executor records one `executor_error` per failure it detects: `abort`
  records the cause before the shutdown and no longer records it again with the exit error; when the
  engine's stream had already ended, the cause waits for the exit and carries its status in that one
  event. After a fatal engine error, the `engine_notice` marked fatal is the cause and no
  `executor_error` repeats it. On Windows a
  coordinator crash kills the engine and its descendants (the Job Object is kill-on-close;
  `TestCrashAndRestartRecoversTheRunningAttemptWithoutRelaunch`), and the next start moves the
  attempt to `recovery_required`. An `ok` result followed by a stdout the post-exit check had to
  close (a descendant held it) ends `ended_ok` when the engine itself exited: the result was
  complete, and only the descendant's later output is lost. This differs from the 2026-10-14
  proposal's case, where the engine itself had to be killed after its result.

- **2026-10-19, executor follow-ups (#57, #62, #73).** On Unix the engine now starts in a
  session of its own (`Setsid`, where it had only a process group), so a backend running without
  a terminal of its own cannot open `/dev/tty`. On Linux, Ada finds the whole tree by session id
  and by parentage: descendants reparented to init or a subreaper, and groups whose leader has
  exited, are both found. Before the kill, the engine's group is stopped (SIGSTOP), and each
  group found is stopped and the tree scanned again until nothing new appears. Each group is
  then killed through a member still bearing the creation time recorded for it. If the group
  kill fails, the engine itself is killed. What the engine leaves behind after a natural exit is
  killed the same way when the attempt ends, as the Job Object does on Windows. A forced kill
  now cuts off the event lines already buffered, as a cancel behind an exited engine does, and
  records "the engine was killed after the grace period" as the reason stdout closed. A
  member's cancel that finds the attempt launching writes a `cancel` event in the transaction
  that decides `ErrAttemptLaunched`, and the accept honours it as it does the owner's stop. The
  macOS limit stays: without `/proc`, Ada kills only the engine's own group while the engine
  runs. Backends that Harness puts in other groups survive a kill there, and nothing is killed
  after a natural exit, because a group id with no creation time to check could name another
  process. A tree walk through `sysctl` would lift this, but only a macOS runner could test it.

- **2026-10-20, M4 in five slices.** M4 is `docs/backlog.md`'s M4.1 the real engine end to
  end, M4.2 checks, M4.3 changes and review, M4.4 the workspace UI, and M4.5 demonstrations.
  M4.1 comes first; M4.2 and M4.3 follow one at a time, since each touches the schema or the
  API; M4.4 can start beside M4.2 and finishes after M4.3; M4.5 is last. The decisions they
  need:
  Check commands are declared per task (argv lists, a working directory inside the worktree, a
  timeout) and are part of the task's revision; they are never discovered from the repository.
  A check still runs the repository's code and the agent's changes with the user's rights, on
  the host, outside any backend sandbox and with network; the UI says so where checks are
  declared and where their results are shown, and the capability matrix lists checks as
  unsandboxed. The execution boundary the 2026-10-13 entry requires before M4b lets a second
  user run anything covers checks as well as the engine. Checks run with the #58 list minus
  `CLAUDE_CONFIG_DIR` and `CODEX_HOME` and under the same never-passed rule; a check may name
  further variables taken from `adad`'s environment, recorded with the check, and a never-passed
  one is refused. The working directory is resolved at run time through no-follow handles
  (M3.3's walk); a link or reparse point on its path refuses the check. The timeout is at most
  30 minutes and the output at most 16 MiB per check, with at most 16 checks per task; output
  beyond the cap is read and discarded, the log marked truncated, and the check keeps running.
  A check's output left in its pipe when it ends is still read, for at most the grace and only
  until a stop; a log either of them cuts short is marked truncated too.
  Checks run in a fresh detached worktree at the tested commit, as the baseline does; the check worktree's path is built from ids and its admin directory recorded at creation, so M4.3's removal applies to it, every directory on the way included (item 8 there); after each check its worktree's tracked files must still match that commit, and a check that changes them does not bind it. Later checks are unaffected.
  Ada commits the agent's result as its own commit ("Agent changes", Ada's author) on
  `ada/<task>` before any check runs, so a check result and a review each bind a commit and not
  a work tree that can still change. The agent had a shell as the user, so Ada trusts none of
  the git state it left: the commit runs through M3's git runner with the git directory named
  explicitly, system and global config off, the clone's config checked against Ada's copy,
  hooks pointed at an empty directory, fsmonitor and signing off, and author and committer set
  through the environment. The branch must still descend from the imported-changes commit;
  the agent's own commits are kept beneath Ada's, and a rewritten or moved history moves the
  attempt to `recovery_required`.
  The same checks run on the snapshot's imported-changes commit as a baseline, in a separate
  detached worktree, once per snapshot and check definition, so a failure that existed before
  the task is told apart from one the task introduced (plan section 3).
  Stop during `verifying` kills the running check's tree and records the rest as not run; a
  restart during `verifying` moves the task to `awaiting_review` with the interrupted checks
  marked; accept moves the task to `accepted`, and an accepted task cannot be refined.
  A review binds the reviewed commit, its check results and the coordinator's ownership
  generation; any later change to the branch invalidates it, as #3 already says of the content
  hash.
  Refine is a new attempt of the same task that continues on `ada/<task>` from its tip, with the
  findings in its prompt. It is a fresh engine session whose actor is the requester and which
  runs on the requester's profile; native continuation stays in M6. So the 2026-10-13 rule "a
  continuation stays in the profile of the attempt it continues" does not apply to refine, and
  an owner refining someone else's attempt never runs on that person's login. Refine is allowed
  from `awaiting_review`, `failed` and `canceled`, and moves the task to `preparing` with the new
  attempt; it is refused for an accepted task. It is also refused while any attempt of the task
  is not ended or is `recovery_required`, since that attempt's engine may still run git (M3.3,
  M3.4). An ended attempt's remaining changes are committed first, so a failed or canceled
  attempt's work is kept. The earlier attempt's worktree, which holds the branch, is then
  removed: only the path built from ids, never following a link or reparse point, then only that
  attempt's admin directory under the clone's `worktrees/`, as M3.3 recorded it, never through
  `git worktree prune` (which would drop a `recovery_required` attempt's entry too), each step
  idempotent after a crash.
  This settles #98, and moves refinement from M7 to M4.3; the M3.3 entry's "M7 removes
  worktrees" now covers export only. Reason: one branch per task keeps the lineage plain, and a
  second branch per attempt would make export choose between them.
  Findings and acceptance (#3) move from M7 to M4.3 with refinement; desktop previews (#5) move
  from M4 to M5, beside the VM preview (plan M5 row). #3's per-read membership check on
  artifacts lands with the first `/v1` route that serves a check log (M4.2).
  Each cell of the capability matrix is `enforced` (by whom, and the live test that showed it),
  `requested` (passed, not verified) or `unsupported`, keyed by the CLI version observed and
  dated; a different installed version shows the cells as unverified. Accepting a flag proves
  only that it was passed. The matrix is built from the pinned `hrn`'s accept and reject
  answers, a static table recorded here when M4.1 lands, and, per plan section 4, an assessment
  of what the CLI loads: repository configuration and hooks in the worktree, user-level
  configuration, plugins and MCP servers under the profile. A worktree holding provider
  configuration or hooks is reported at inspection and shown on the task, and again when an
  attempt's changes add or alter any of them: marked in Changes, and shown before a refine
  starts. Its rows include
  model discovery and enforceable limits. Mode `ask` stays refused until an engine protocol with
  approvals exists (#7). Readonly is the default mode, and yolo is never preselected.
  The expected engine SHA-256 is built into `adad` from `build-engine.sh`'s output, never read
  from beside the binary.
  A folder enters only through Electron's dialog in main, which hands the path to `adad`; the
  renderer never types one (#5). `adad` cannot tell main from the renderer on the pipe, so the
  bridge enforces it: its method takes no path, and the generic bridge refuses a `path` field on
  the inspect and import routes from the renderer.
  Fonts (Source Sans 3, JetBrains Mono) are bundled; the app loads nothing remote.
  The live runs of M4.1 are the first real claude and codex runs through `adad`, and with them
  the live check of the #58 environment list. The list cannot stop a CLI that bills per token
  from its own stored login (`codex login --with-api-key`, claude's `apiKeyHelper` or an `env`
  block in its settings). So before each live run of M4.1 and M4.5, each CLI's own status
  command must show a plan sign-in, and its settings must hold no `apiKeyHelper` or key in
  `env`; the output is recorded with identifiers masked. Live runs are behind an explicit opt-in
  that CI never sets, with a turn and time cap.

- **2026-10-25, M4.1 the real engine (#112).** Points the backlog entry left open.
  Engine identity: `scripts/build-engine.sh` builds reproducibly (no cgo, `-trimpath`,
  `-buildvcs=false`, `-ldflags=-buildid=`, the pinned toolchain, no user go env file, `GOFLAGS`
  or `GOAMD64`-style tuning), so a new pin's hashes are produced by cross-building every target
  from one host, `GOOS=<os> GOARCH=<arch> bash scripts/build-engine.sh <clean checkout>`, and
  pasting each printed `pin entry` into `engine/engine.json`'s `sha256`; the script fails when a
  build differs from a recorded hash. Proof at `8dd2659`: Windows 11 (go1.26.4 windows/amd64)
  and a `golang:1.26` Linux container (go1.26.4 linux/amd64 via `GOTOOLCHAIN`) each built all
  five targets from the same clean clone and got the same bytes: windows/amd64 `ceb7e138…`,
  linux/amd64 `95a9c4ee…`, linux/arm64 `a9515453…`, darwin/amd64 `02c0a011…`, darwin/arm64
  `4fb8ee2b…` (full values in the pin). The pin is embedded into `adad` (`engine/pin.go`,
  `go:embed`); nothing beside the binary is read for it. `adad` finds the engine through
  `-engine` or as `hrn`/`hrn.exe` in its own directory, hashes it before serving and refuses to
  start on any other hash; with no engine anywhere it serves without one, as before.
  `-engine-sha256` stays, for the desktop's launcher, but may only repeat the embedded hash.
  Only the end-to-end test build of `adad` (`-tags=fakeengine`, built by `scripts/test-e2e.sh`)
  takes the expected hash from that flag, to run its fake engine; the switch is a compile-time
  constant, and no release build sets the tag (`TestAReleaseBuildNeverTakesTheExpectedHashFromAFlag`).
  The capability matrix is `internal/engine`'s static table, recorded 2026-10-25 against
  claude `2.1.284` and codex `0.163.0-alpha.11` (each CLI's own `--version` on the owner's PC).
  Its sources, all at the pin: `internal/agent/claude.go` (readonly is `--permission-mode
  plan`, auto `acceptEdits`, yolo `bypassPermissions`; `--max-turns`; options model, mode,
  effort, timeout, max_turns, mcp), `internal/agent/codex.go` (readonly is `--sandbox
  read-only`, auto `--sandbox workspace-write`, yolo `--dangerously-bypass-approvals-and-sandbox`;
  options model, mode, effort, timeout), `internal/agent/cli.go` (the advertised capabilities),
  `internal/execproto/protocol.go` (mode `ask` and any option a backend does not list are
  rejected `unsupported`; `approvals: false`), `docs/exec-protocol.md`, and Harness's
  `TestCLIStopsOnTimeout` for the time limit. The table:

  | Row | claude | codex |
  |---|---|---|
  | read-only (readonly) | requested: plan mode, the CLI's rule, not a sandbox | requested: codex's read-only sandbox |
  | workspace writes and shell (auto / yolo) | requested: acceptEdits / bypassPermissions, nothing keeps it in the worktree | requested: workspace-write sandbox / no sandbox |
  | network | unsupported in every mode | requested (readonly, auto: the sandbox keeps it off), unsupported (yolo) |
  | approvals | unsupported (#7) | unsupported (#7) |
  | continuation | unsupported until M6 | unsupported until M6 |
  | cancellation | enforced by adad on Windows and Linux (process tree), requested on macOS (process group) | enforced by adad on Windows and Linux (process tree), requested on macOS (process group) |
  | usage reporting | requested (turns, tokens, cost) | requested (tokens) |
  | model discovery | unsupported: a model is passed as given | unsupported |
  | time limit | enforced by hrn's timeout | enforced by hrn's timeout |
  | turn limit | requested: `--max-turns` | unsupported |
  | checks (M4.2) | unsandboxed | unsandboxed |

  Readonly cells name the live run that will show them; none is `enforced` by a CLI until a live
  run has. Only the cells that depend on the CLI read `unverified` for another installed version
  (or when no CLI or no version is found, or the engine's hello answers differently from the
  table); what adad and hrn hold does not depend on the CLI. The installed version comes from
  the engine's hello (which names the CLI it found) and the CLI's own `--version`, run directly
  with the #58 environment and a 10 s timeout, never through a shell, so on Windows only an
  `.exe` is run and a `.cmd` shim reads unverified; the probe is cached for five minutes.
  `GET /v1/capabilities` serves it to any account of the coordinator, not only to members of a
  project, since it is about the host and holds nothing of a project's. A start the matrix
  refuses answers 409 `unsupported_options` before the transaction, so nothing is recorded,
  prepared or cloned. A start may set `max_turns` and `timeout`, recorded on the attempt
  (migration 0008) and sent to hrn only when set: the live run's caps go through `adad` this
  way, and codex's missing turn limit is refused rather than ignored.
  Provider configuration: any work-tree path through `.claude` or `.codex`, or named
  `.mcp.json`, in any case. Inspection reports them as the non-blocking finding
  `provider_configuration` (CLAUDE.md and AGENTS.md stay in the instruction files); a snapshot
  records those its worktree will hold, and the task shows them. An attempt's changes are found
  by walking its worktree, not through git, since an ignored `.claude/settings.local.json` is
  loaded all the same: the provider files' contents (links by target, never followed) before the
  engine starts and again after its whole process tree has ended, recorded on the attempt as
  `provider_changes` with `provider_flagged`, which M4.3 marks in Changes and shows before a
  refine. A walk past 200,000 entries or one that fails flags the attempt rather than passing it.
  User-level configuration (plugins, MCP servers, `apiKeyHelper`, keys in `env`) is read only by
  the live harness's preflight and never sent over the API.
  The live harness is `cmd/ada-live`: it refuses unless `ADANEXT_LIVE=1`
  (`TestTheHarnessRefusesWithoutTheOptIn`; `TestCINeverSetsTheLiveOptIn` reads the workflows and
  `check.sh`), needs the backend named, caps each run at `-timeout` (default 3m, at most 10m) and
  claude at `-max-turns` (default 3), refuses a sign-in that is not a plan
  (`claude auth status`: `authMethod` claude.ai, first-party, a subscription; `codex login
  status`: "Logged in using ChatGPT") or settings with an `apiKeyHelper`, a key or provider
  switch in `env`, an API key in codex's config or `auth.json`, and writes its results with
  identifiers masked under the state directory. `-dry-run` does everything but the start.

- **2026-10-25, M4.2 checks and Windows job wait (#114, #108).** Points the backlog entry left open.
  1. Check definition JSON shape in the task API: each entry in `task.checks` (accepted on
     `POST /v1/tasks` and `PUT /v1/tasks/{id}/checks` under `If-Match` in `draft` or `ready`, at
     most 16 per task) is `{"name": string, "argv": [string, ...], "workdir":
     string, "timeout": string, "max_output_bytes": int64, "env": [string, ...]}`. `workdir` is a
     relative slash path inside the worktree (`.` or empty for the root; `..`, absolute, drive or
     UNC paths refused), `timeout` is a Go duration in `(0, 30m]` defaulting to `"30m0s"`,
     `max_output_bytes` is in `(0, 16 MiB]` defaulting to `16777216`, and `env` names additional
     environment keys to forward from `adad`'s environment (refusing credential-profile keys
     `CLAUDE_CONFIG_DIR` and `CODEX_HOME` and every never-passed key of #58). Updating checks bumps
     the task's `revision`.
  2. Check result state names: `passed`, `failed`, `timed_out`, `killed`, `not_run`, `interrupted`
     and `changed_tree` (plus `running` while a check is in flight). A check that modifies or
     deletes tracked files in its detached worktree is recorded as `changed_tree` with an empty
     `bound_commit`. Stop during `verifying` kills the active check's tree (`killed`) and records
     remaining checks as `not_run`. A coordinator restart during `verifying` moves the task to
     `awaiting_review`, marks any in-flight check `interrupted`, and records any remaining declared
     checks as `not_run`.
  3. Invalidation: a check result that leaves its worktree's tracked files unchanged binds the
     tested commit in `bound_commit` (empty when `changed_tree`, `killed`, `not_run` or
     `interrupted`). On task and check-result reads, `invalidated` is true whenever `bound_commit`
     is empty, differs from the current tip of `refs/heads/ada/<task>` in Ada's clone, or that tip
     is unknown. The API reads the tip through `source.Workspaces.BranchTip` and passes it to the
     store, which reads no ref itself.
  4. Baseline storage: baseline runs live in `check_baselines`, keyed by
     `UNIQUE(snapshot, definition_hash)` where `definition_hash` is the SHA-256 of the normalised
     `CheckDefinition` JSON, with their log artifacts referenced in `artifacts` as
     `baseline:<id>`. Each `check_results` row links to its baseline via `baseline_id`, and API
     reads embed the baseline summary on each `CheckResult` (`baseline`) alongside `new_failure`
     (the check failed on the tested commit while the baseline passed) and `baseline_failure`
     (both failed).
  5. Process-tree termination wait (#108): on Windows, `terminateAndCloseJob` queries
     `JobObjectBasicProcessIdList`, calls `TerminateJobObject`, opens `SYNCHRONIZE` handles on the
     assigned PIDs, waits boundedly with `WaitForSingleObject`, and polls
     `JobObjectBasicAccountingInformation` until `ActiveProcesses == 0` before closing the job
     handle. On Linux, the supervisor tracks the root's session, the sessions its real
     descendants lead, and their descendants (catching `setsid` and double-fork descendants), and
     waits boundedly until `/proc/<pid>` is gone or zombie (`Z`/`X`); the 2026-10-26 entry adds the
     subreaper.

- **2026-10-26, M4.2 review fixes (PR #115).** The first review of `b5cba52` found that checks
  trusted files the agent can write and that Linux tracking took unrelated processes.
  1. Ada's clone config is checked against one copy Ada writes outside the clone,
     `<state>/projects/<id>/ada-config`, and that copy against its SHA-256 in SQLite
     (`clone_configs`, per project, written with the workspace row). An agent or a check can
     rewrite any file under the state directory with the user's rights, the database included,
     so this catches a config changed by mistake, not by a determined process (the 2026-10-26
     second-review entry, point 8). No copy is kept in the clone or in a worktree's git
     directory.
  2. Every git call on a worktree's git directory sets `GIT_COMMON_DIR` to the clone, and a
     worktree whose `commondir` file does not resolve to the clone (`os.SameFile`) is refused, so
     a repointed common dir is refused before git reads its config (a `filter` that runs on
     `git add`).
  3. Ada's commit stages the agent's changes through a fresh temporary index read from the
     branch head, and a check's tracked files are compared with the tested commit through one
     read from that commit, so nothing the agent or the check left in its own index
     (`assume-unchanged`, `skip-worktree`, stat data) can hide a change.
  4. Linux process trees no longer take a process for its working directory, and follow a
     session only when a real descendant leads it (its leader's creation time recorded, so a
     reused id is not taken). `adad` makes itself a child subreaper
     (`PR_SET_CHILD_SUBREAPER`), so a daemon that leaves its session after its parent exits is
     reparented to `adad`, not to init. Such an orphan (a child of `adad` outside `adad`'s own
     session, not a supervisor's root) is taken by a closing supervisor only while no other
     supervisor is live (one not started yet, or whose root still runs): every process `adad`
     starts in a session of its own is a supervisor's root, so the orphan came from a
     supervised tree, and with the plan's concurrency of one there is no doubt whose. More than
     one attempt at once is refused on Linux (the second-review entry, point 4). `adad` reaps only tree members that exited as its own children, by pid
     with `wait4`, never another supervisor's root (its `cmd.Wait` reaps it) and never with
     `wait(-1)`, so no exit status `os/exec` waits for is taken.
  5. A check Ada could not run (its worktree could not be prepared or inspected, its working
     directory was refused, the process did not start) is `not_run`, binds nothing, and a
     baseline run refused that way is not kept, so the next attempt runs it again. Any storage
     error while verifying is recorded as an `executor_error` event, the checks without a
     result are recorded `not_run`, and the task still moves to `awaiting_review`.
  6. Each check result and baseline records the environment's keys (never values) and the
     duration in milliseconds. `GORACE` no longer reaches a check.
  7. `POST /v1/tasks/{id}/cancel` during `verifying` asks the executor to kill the running check
     and record the rest as not run. The refine route and `refinement -> ready` are not in this
     slice: M4.3 builds refine. `GET /v1/tasks/{task}/checks/{id}/log` serves only that task's
     runs and the baselines they were compared with.
  8. Not fixed here: the UI's statement that checks run unsandboxed, where checks are declared
     and where their results are shown, lands with M4.4, which builds the UI.

- **2026-10-26, M4.2 second review (PR #115).** The re-review of `7b00cd5` confirmed the first
  review's fixes and found these.
  1. Ada's hooks directory (`core.hooksPath`, `<state>/git/hooks`) must be a real, empty
     directory, not a link, at the start of each operation that runs git on the clone or a
     worktree (a sync and the Prepare that follows it, Ada's commit, a check worktree's
     preparation and inspection): git runs hooks from it that `--no-verify` does not skip
     (`post-index-change`, `reference-transaction`, `post-commit`, `post-checkout`). Otherwise
     the operation is refused as a workspace mismatch. The directory is shared by all projects:
     at the default concurrency of one no engine or check runs in between; with more at once
     (Windows, macOS) another project's process could plant a hook in between, which is within
     point 8's limit.
  2. `source.CommitAgentChanges` returns the imported-changes commit it verified with the
     tested commit; the executor no longer reads it from the agent's worktree git directory.
  3. Only `git diff`'s exit 1 makes a check `changed_tree`; a worktree, git directory or config
     the check moved or changed still does. Any other failure of Ada's own git calls while
     inspecting a check's worktree is an error: the run is `not_run` and never kept as a
     baseline.
  4. `adad` refuses `-concurrency` above 1 on Linux. An orphan that leaves its session (a
     `setsid` daemon from one attempt's engine) can't yet be told to belong to one attempt
     rather than another, and could outlive that attempt's supervisor and run during its commit
     and checks. Raising the limit waits for that attribution.
  5. After its deadline, waiting for a Linux tree makes one more non-blocking `wait4` pass over
     every member, so one stuck process leaks no zombies. A failed `PR_SET_CHILD_SUBREAPER` is
     reported, and the engine or check does not start.
  6. Mutation responses mark any check result they carry against the branch tip, as GET does.
  7. Tests added for the clone as `GIT_COMMON_DIR` in a worktree's git calls, and for the
     `executor_error` event a storage error while verifying records.
  8. The trust boundary, stated as it is. A check or an agent runs with the user's rights and
     can still write the state directory: `adanext.db`, the clone's objects and refs, Ada's
     hooks directory, and Ada's copies of the clone config. M4's checks of the clone config, the
     hooks directory, the worktrees and the trees therefore catch tampering by mistake or by a
     careless agent, not by a determined one. The real boundary is the M5 guest: as
     `docs/plan.md` section 4 says, a worktree is a development boundary, not protection
     against hostile code. The title of commit `7b00cd5` ("checks trust nothing the agent can
     write") claims more than this and is read with this limit.

- **2026-10-26, M4.2 CI failure (PR #115).** `TestExitedEngineWithDescendantStderrEndsOK` failed
  on GitHub's runner: the info event for a descendant holding stderr after the engine exited was
  missing. Another test's attempt, closing at the same moment, had killed that descendant. The
  descendant was reparented to `adad` in its own engine's session, and the first review's
  orphan rule (point 4) let any closing supervisor take it once the owning supervisor's root
  had exited, though that supervisor was still open, waiting for the engine's stderr. The rule
  now also leaves an orphan to any open supervisor that holds it: in its root's session, in a
  session it recorded, or seen by its scans. A descendant that left its session before its
  supervisor ever scanned stays the limit of the second review's point 4, which keeps Linux at
  one attempt at a time. Under that limit no two supervisors are open at once in `adad`, so only
  the tests, many executors in one process, met the fault. Reproduced in Docker with two CPUs,
  `-race -cpu=1,2 -count=8` over the package's parallel tests: 6 failures in 16 runs before the
  fix, none after; `TestASupervisorLeavesAnotherTreesOrphanInItsSessionToThatTree` fails before
  it.

- **2026-10-26, M4.1 live runs (#112, PR #116).** The live runs of 2026-10-25 (M4.1's evidence,
  "Live runs") change two readonly cells of the 2026-10-25 M4.1 entry's table. Codex's read-only
  cell moves from `requested` to `enforced`: by codex's read-only sandbox (`codex --sandbox
  read-only`), which denied the run's write of the probe file in the worktree ("Access to the
  path ... is denied"); shown by `cmd/ada-live readonly run (write asked, access denied)` with
  codex 0.163.0-alpha.11 on 2026-10-25. Claude's stays `requested`, its caveats now stated:
  plan mode refused the write, but it is the CLI's rule, not a sandbox; it wrote its plan file
  under the user's profile (`~/.claude/plans`), outside the worktree; and the fixture's project
  hook ran in readonly mode. The rows now read:

  | Row | claude | codex |
  |---|---|---|
  | read-only (readonly) | requested: plan mode, the CLI's rule, not a sandbox; it writes its plan file under the user's profile, and project hooks run | enforced by codex's read-only sandbox (`cmd/ada-live readonly run (write asked, access denied)`, 0.163.0-alpha.11, 2026-10-25) |

  Readonly cells name the live run that shows them; a CLI's cell is `enforced` only once a live
  run has shown it, and only for the version it ran: another installed codex version reads
  `unverified`, with `enforced` as the recorded status. The live harness masks identifiers in
  what it records, the attempt id among them, also where a line break splits it.

- **2026-10-26, M4.4 split: a UI foundation first, and a dark workshop preset.** The owner asked
  for a UI foundation in M4.4: "tokens, durations, motion switch, effect registry, contrast
  check, Ctrl+P palette, resize handle, light default plus dark workshop preset". M4.4 is split
  in two. M4.4a UI foundation lands the token tiers, the two themes switched before first paint,
  by a blocking script file in `<head>`, so the CSP keeps `script-src 'self'`,
  a WCAG AA contrast script run by `scripts/check.sh`, the motion rules with one kill switch
  beside `prefers-reduced-motion`, one effect registry, the Ctrl+P command palette and one
  resize-handle component. M4.4b The workspace UI is the earlier M4.4 text, built on M4.4a.
  M4.4a touches only `ui/`, so it can run beside M4.3; M4.4b comes after both. This amends plan
  section 3, which says "a light default theme with dark mode": the owner chose Ada's light
  slate default plus a dark "workshop" preset as the second theme. The base set adds no new
  dependency: the palette is a native `<dialog>` written by hand, and the contrast check is a
  script. Reason: one set of tokens, motion rules and shared parts first keeps the workspace UI
  from growing a parallel style or effect system per component.

- **2026-10-28, M4.3 changes and review (#118, settles #98).** Points the backlog entry left open.
  1. Migration 0010 adds `attempts.refines` (the attempt a refine continues), `workspaces.imported_commit`
     (the task's imported-changes commit, recorded by the first attempt's preparation and carried by
     each refined one) and `workspaces.removed`, and the `findings` and `reviews` tables. A task
     prepared before 0010 has no recorded imported-changes commit: its changes and files answer 409
     `no_changes`.
  2. Changes shows the newest attempt with an agent-changes commit, from the imported-changes commit
     to it. Caps: 1000 files, 512 KiB per patch, 8 MiB of patches in all; rename threshold 50%, no
     copy detection, `--full-index`. A path, and a patch, is the JSON string when its bytes are
     UTF-8 and also base64 in `*_raw` when they are not. A file under `.claude/` or `.codex/`, or
     named `.mcp.json`, is marked `provider`, beside the attempt's recorded provider changes. Files
     lists at most 5000 entries and reads at most 1 MiB, walking the commit's trees by object id;
     a symlink shows its stored target (4 KiB at most) and is never descended into. Both check the
     clone config against Ada's copy first; a difference is 409 `workspace_mismatch`.
     Review round 1 (PR #122): a type change, which git's patch writes as a deletion and an
     addition under two headers, keeps both with its one file, and more patches than listed
     files is an error unless the list was cut. Submodule pointers are shown: the diffs add
     `--ignore-submodules=dirty` after the runner's `all`, and Files gives a submodule's recorded
     commit. Git's listings (`--raw`, `--numstat`, `ls-tree`) are read as a stream: the first
     records kept, the rest counted, and reading stops at 1,048,576 records or 64 MiB, where
     `total_capped` says the total is a lower bound. The clone's `info/attributes` and Ada's copy
     of the user's attributes file are compared with copies Ada keeps outside the clone, written
     with the config, so an agent's `* -diff` is a workspace mismatch, not hidden patches; a
     clone synced before this has no copies and refuses until its next preparation syncs it.
     Review round 2: each copy holds the bytes Ada wrote, not the clone's file read back. The
     copies have no hash in SQLite, unlike the config, so they fall inside the boundary of item 8
     of the M4.2 second review: they catch a careless agent, not a determined one. A clone without the copies (no
     `ada-attribute-copies` mark) that holds an attributes file is refused with a plain error,
     409 `workspace_mismatch` over HTTP, and an ended attempt in it is not moved to recovery. A
     read error from git is an error, not `total_capped`. Final review: a refine checks the clone
     before it commits or removes anything, whatever the task's state, so an older clone or a
     changed clone config refuses it with 409 `workspace_mismatch` and the worktrees stay; only a
     worktree's own mismatch moves its attempt to `recovery_required`.
  3. Findings attach to the attempt the task shows, at most 200 per task and 16 KiB each, any
     current member. A refine's prompt carries the findings of the attempts since the newest
     earlier one with a worktree (that one included), so a refine withdrawn while queued loses
     none; with none recorded the prompt says so. Findings from any member are carried into the
     requester's refined attempt, which runs on the requester's profile, by design; the refine
     response lists the ids of the findings it carried. A 201st finding is 409
     `too_many_findings`.
  4. Accept takes `{"commit","generation"}` under If-Match from `awaiting_review`. The commit must
     be the newest attempt's agent-changes commit and the branch's current tip, the generation the
     coordinator's current ownership generation (Changes returns both); otherwise 409
     `stale_review`. The review row records the commit, the generation and that attempt's check
     results marked against the tip. A refused accept or refine by a member who is neither the
     newest attempt's actor nor an owner is 403 `forbidden`; a non-member gets 404.
  5. States: `awaiting_review -> accepted` and `awaiting_review | failed | canceled -> preparing`
     (refine). The 2026-10-11 edges `awaiting_review -> refinement -> ready` are removed; the
     `refinement` state stays in the schema, unreachable.
  6. Refine runs its git work in the request, before the transaction that records the attempt:
     for each earlier attempt with a worktree not yet removed, Ada's commit of its remaining
     changes (as in M4.2, skipped when it already has one), then the removal, each recorded
     (`tested_commit`, `removed`). So a refused, failed or interrupted refine is sent again and
     each step finds its work done. A commit that finds the worktree no longer matching moves that
     ended attempt to `recovery_required` with a recovery event, and the refine is refused, as it
     is for any `recovery_required` attempt; the task keeps its state. The executor's own
     knowledge also refuses it (409 `attempt_active`) while an attempt's run has not returned,
     whose engine tree may still be torn down after its end is recorded.
  7. The provider changes of the newest attempt with a worktree are "shown before a refine" as a
     409 `provider_configuration_changed` carrying them, until the request sets
     `acknowledge_provider_changes`; nothing is committed or removed before that.
  8. Removal never follows a link: the attempt's directory, built from ids, is removed entry by
     entry with each entry Lstat-checked, a link or junction removed as itself; the project
     directory, its `worktrees/`, the clone and the clone's `worktrees/` must be real directories,
     else the removal is a workspace mismatch. The admin directory is `repo.git/worktrees/<attempt>`,
     the one Prepare verified the worktree uses. A real directory is made 0700 before it is read,
     so a read-only directory an agent left does not block removal on Unix. The shared removal no
     longer changes a link's
     target mode: it chmodded the path before removing it, which on Unix followed a symlink and
     made its target directory unreadable to others (seen in the Linux leg, fixed for check
     worktrees too). A check's worktree and admin directory follow the same rule (2026-11-06):
     the project directory, `checks/`, `checks/<attempt>`, the clone and the clone's
     `worktrees/` must be real directories, else removing it is a workspace mismatch that leaves
     the link and the check's lease in place for a later sweep, and preparing a check there is
     refused, the check recorded as not run. A refused removal is recorded (#143, 2026-11-20):
     migration 0012 keeps its reason on the lease, and a new reason appends one
     `check_cleanup_refused` event to the check's attempt, which the activity shows as a warning;
     later sweeps with the same reason add nothing.
  9. The refined attempt is prepared by `Workspaces.Continue`, not by a sync: no fetch, the clone
     config checked against Ada's recorded hash, the branch required at the earlier attempt's
     agent-changes commit and descending from the base commit, and nothing of the snapshot
     applied again. Its baseline checks run on the task's imported-changes commit, not on the
     commit the attempt started from.
  10. The requester's profile: until per-user credential profiles land (M4b), a profile is the
     attempt's actor, so a refine's attempt records the requester as its actor and the
     continuation rule of 2026-10-13 does not carry the earlier actor over.

- **2026-10-28, M4.4a UI foundation (#119).** Points the backlog entry left open.
  1. The two loops (the busy spinner and the loading shimmer) run for a multiple of
     `--dur-350`, with the one easing; nothing else loops, and neither runs once loading ends.
  2. Ctrl+P opens the palette on all scopes, Ctrl+Shift+P on quick actions alone, which reads
     nothing from `adad`. Tasks are read with `listTasks` when a scope that shows them is first
     shown, and read again on the next open rather than cached, so the palette never lists a
     stale state. Recent holds the last five choices for the page's life.
  3. The motion switch, like the theme, is a per-device choice in `localStorage`
     (`ada.motion`); nothing turns it off by itself.
  4. Contrast pairs: every pair the stylesheets draw. The text strengths, accent text and
     accent foreground; each status colour on all five backgrounds and on its own `-dim`;
     `text-1` (and code, which inherits it) on each `-dim`; and as UI parts the accent on the
     backgrounds and on `accent-dim`, the focus ring and the control borders (`border-2`,
     `border-3`). `border-1` is a decorative divider and is not checked; the focus ring is drawn
     outside the control, so it is checked on the backgrounds.
  5. A corner of the resize handle reports its width as the separator's value and both sides in
     `aria-valuetext`.
  6. Choosing a project in the palette filters its tasks by that exact project id, shown with a
     "Show all" button, rather than by a text search for it.

- **2026-10-28, M4.4b the workspace UI (#120).** Points the backlog entry left open.
  1. Fonts: Source Sans 3 (`@fontsource/source-sans-3` 5.3.1) and JetBrains Mono
     (`@fontsource/jetbrains-mono` 5.3.0), both SIL OFL 1.1, exact pins in `ui/package.json`, the
     only dependencies the slice adds. Only the Latin and Latin Extended subsets, Source Sans 3 at
     400 and 600 and JetBrains Mono at 400, are imported; other scripts fall back to the system
     faces. Vite copies the files into `ui/dist/assets` (`assetsInlineLimit: 0`, since the CSP's
     `font-src 'self'` refuses `data:` URLs), so they load from the page's own origin under the
     unchanged CSP and nothing is fetched from a remote host; `check-dist.mjs` fails a built
     stylesheet whose font is remote, inlined or missing. JetBrains Mono's ligatures are turned
     off wherever code, paths and patches show, so `!=` reads as two characters.
  2. The import flow's path: main opens the native dialog (`chooseFolder`, no arguments) and keeps
     the chosen path behind a random handle, bound to the window that chose it, for 15 minutes and
     until a task is created from its snapshot. Inspect, import and snapshot take the handle; the
     bridge refuses any argument object carrying a `path` field (`path_refused`) and a handle that
     is unknown, expired or another window's (`folder_expired`). An `already_imported` refusal
     keeps that project on the handle, so the owner continues with a new snapshot of it.
  3. Refusals now carry the fields some answers hold beside the code (blockers, project, tasks,
     path, provider changes) through the bridge as `details`.
  4. "Include these changes in the new feature branch" is the default offer and can be declined:
     the snapshot body takes `include_changes` (true when absent); false stores no staged or
     unstaged patch, so the snapshot is the base commit plus the chosen untracked files. The flow
     shows the offer as a checkbox, checked, with the staged and unstaged paths listed, and lets
     the owner choose the untracked files one by one. A file that looks like a credential (the
     rule of `internal/source`'s `sensitive`, mirrored in `ui/src/workspace/sensitive.ts`) is
     marked and unselected; choosing it sends it in `include_sensitive` too. With more untracked
     files than a snapshot takes (1000), none is preselected and the flow says so.
  5. The policy: readonly is preselected and a backend change goes back to readonly, so yolo is
     never preselected; each mode shows the matrix's cells for the chosen backend (enforced by
     whom, asked and not verified, not offered), and yolo lists what it turns off. Mode `ask` is
     shown as refused, with the matrix's reason. A task's policy chosen at creation is the one its
     Start uses; Start and refine offer the picker again.
  6. Accept binds the changes last read in the work area: their commit and generation, and it is
     disabled until they are read, and while they are stale.
  7. The status bar's agent is the attempt's own: a task's attempt in `/v1` now carries the
     backend, model, effort and mode it was started with (read from the `attempts` row, no
     migration). Executor is always local until M5.
  8. Check logs reach the renderer as text, at most 1 MiB of each (the rest stays an artifact);
     adad's truncation mark and the bridge's own cut are both shown.
  9. Projects in the navigation are the distinct projects of the listed tasks plus those imported
     in this window; a project's name is known only for the latter (no project list route yet).
     The palette's project scope is unchanged.
  10. Review round 1 (PR #123): the review panel is keyed by task and attempt, so an
     acknowledgement of provider changes never carries to another task; a refusal's blockers and
     refused path are shown; provider paths, a check's directory and environment keys and a
     tool's name are marked like every other repository text; the marked characters are the
     classes Cc, Cf, Zl and Zp (tab and, in multi-line text, newline excepted) plus the Hangul
     fillers; a file's patch is in the page only while its row is open; a check log's refusal
     keeps its request id and details.

- **2026-10-29, M4.5 time and turn limits in the policy picker (#124).** The demonstration has to
  run mode auto under a time and a turn cap through the app, and the UI had no way to set them,
  though `adad` has taken `timeout` and `max_turns` on a start since M4.1. So the picker offers
  them, and the bridge passes them on.
  1. Fixed choices, not free text: a time limit of none, 2m, 5m, 10m or 30m, and a turn limit of
     none, 3, 5, 10 or 25. None is the default, and an unset cap is not sent.
  2. Each is offered only where the backend's `options` in the capability matrix list it: the time
     limit for claude and codex, the turn limit only for claude (codex has no turn limit, M4.1).
  3. `adad` owns the ranges (a turn limit of 1 to 1000, a time limit up to 24 hours) and the
     matrix check; the bridge checks only the shape (a positive whole number of turns, a duration
     string of at most 32 lower-case characters) and refuses unknown keys.
  4. A backend change clears both caps, as it already returns the mode to readonly; a mode change
     keeps them.
  5. A refine takes the same caps as a start, through the same policy shape.

- **2026-10-31, the experience card and a new engine pin (#128).** Harness's experience design
  (its `docs/experience.md`, slice 4) puts a card for the person's level, week and streak in this
  app; the owner chose on 2026-10-31 to build it here. Harness #728 added `hrn bot stats --json`
  for it, a versioned object other programs read.
  1. The pin moves to Harness `823864e` (the merge of that command), built with
     `scripts/build-engine.sh` for all five targets; a second windows/amd64 build matched its hash.
     The jump spans many Harness changes, so its `exec` protocol was read against what Ada uses.
     New event kinds (`usage`, `compaction`, `quota`) arrive on every real run, and the protocol
     now says a supervisor ignores kinds it does not know; Ada aborted the run on them, which the
     fake engine could not show. Ada now skips an unknown kind and still refuses an event with no
     kind, and the fake engine sends `usage` in a normal run. The rest is safe as it stands: the
     new `limited` status falls under "not ok", Ada always names the backend and sends no
     `purpose` or `fresh`, and a missing backend preference file in Ada's engine home means none.
  2. `adad` runs the pinned, verified engine as `bot stats --json` with the person's own Harness
     home (`HRN_HOME` from adad's environment, else `~/.hrn`), not the isolated home Ada's runs
     use: the ledger is one per person, and the command only reads it (no exercise picked, no
     rebuild, no network), with the same allowlisted environment as every other engine start (no
     keys or tokens). Five seconds, 256 KiB of output; only `version` 1 is accepted, and fields
     added within version 1 are ignored, as Harness's records are additive.
  3. `GET /v1/experience` answers the object, the game switched off as `{"version":1,
     "enabled":false}`, no engine as `engine_unavailable`, and a failed, slow, oversized or
     unknown answer as `experience_unavailable`. The card draws nothing when the game is off, and
     an exercise's material only while it is unanswered, as the engine gives it.
  4. Ada's own growth card and her spoken lines are later slices of the same design.
- **2026-11-06, a secret scan of the agent's changes (#130).** Nothing between an agent's edit
  and an export looked for credentials it wrote: a key pasted into a fixture, a `.env` it
  created. The owner chose on 2026-11-06: acknowledge at accept, block at export.
  1. After Ada commits an attempt's changes, before its checks, `adad` scans the lines the
     changes add since the imported-changes commit (the diff the review shows, through the same
     git runner, with caps of 5000 files, 1 MiB per file and 32 MiB in all) with versioned rules:
     fixed key formats, a secret-looking name given a literal, and key files by name (`.env`,
     `id_rsa`, `*.pem` and the like). Migration 0011 stores each scan with its rules version.
  2. A finding holds the path, line and rule, never the value. The issue also named a hash of
     the match and a masked copy of the line; neither is kept. A plain hash of a short password
     can be reversed, and the review's diff already shows the line, so a masked copy adds a
     second store of the line's other text and nothing the reviewer lacks.
  3. Binary files, files past the caps and a scan that could not read the changes are shown as
     not scanned, never as clean. Past 1000 findings a scan stops recording, and accept is
     refused (`too_many_secret_findings`): refine to remove them.
  4. Accept answers each open finding: a test value joins the project's allow-list (path and
     rule, with a required reason) and is not reported again; a real secret is recorded with the
     review, and the user is told to rotate it, since the agent's CLI and its provider have seen
     it. Ada never tries a key: that would send it somewhere. One allow-list entry covers every
     finding of its path and rule, so a test value and a real secret of the same path and rule
     are refused together. A path that is not UTF-8 is kept, and allow-listed, by its bytes.
     A scan of another commit than the one reviewed refuses the accept (`secret_scan_stale`).
     A value is passed over as a placeholder only when the whole of it is one (`${...}`,
     `<...>`, a filler of x or *), never because it contains such a marker.
  5. The export half waits for M7's export, which is not built: it is in M7's entry in the
     backlog. An attempt scanned before this change has no scan, and its review says so.
- **2026-11-06, M6 checks that the cited evidence supports each claim (#131).** `docs/plan.md`
  (section 3, "Resume summary") validates evidence ids so a summary cannot invent references, and
  M6's completion evidence is "valid citations". An id that exists is not yet a claim that holds: a
  summary can cite a real check run and say it passed when it failed. M6 adds a second check per
  claim, recorded in its backlog entry: typed claims against structured evidence in code first. Each
  free-text claim quotes a short span of the evidence it cites, and code checks that the span
  appears there after normalizing whitespace and case in both. A quote that is missing, empty after
  normalizing, or not found reads "quote not found" and goes to no model, so a citation of evidence
  that does not hold the quoted text costs no model call. A quote that is found shows only that the
  text is there, so only those claims go to an optional local classifier (supports, contradicts,
  does not address), never a service billed per call; when the classifier is off or fails, such a
  claim reads "support not checked". The classifier is a second, optional model use beside the one
  section 3 allows ("use a model only to synthesize the bounded packet"): it only labels a claim
  against the evidence it cites, and its label is shown as a model's judgement, apart from observed
  facts. Nothing is built before M6 is sliced.
- **2026-11-21, the desktop waits for adad's launcher before its 15 s (#138).** Inside a
  Windows job that refuses breakaway, adad's launcher starts the serving process through the
  PowerShell broker. A cold Windows PowerShell start took 19.6 s and 29.9 s on a busy runner,
  past the broker's 12 s and the desktop's 15 s counted from the spawn. The desktop now watches
  the launcher it spawned on every platform: while it runs the wait is bounded at 75 s, a
  launcher that fails ends the wait at once with the start-up log named, and the 15 s for the
  serving adad count from the launcher's exit. The broker's limit is 60 s. Of the issue's
  options this keeps PowerShell and the process-starting path as they are; a desktop retry
  would add a second launch, and calling WMI through COM would add Windows-only code there.
- **2026-11-23, `adad` as a headless server on a Linux VM or VPS (#147).** The owner wants `adad`
  to run on its own on a Linux machine, a local VM or a rented server, and be used from anywhere:
  the desktop app on Windows, Linux or macOS, a browser, and a phone's browser (Electron does not
  run on phones; the web form does). M4b, not started, specifies much of a server: one API on a
  TLS listener, local accounts, passkey sessions, per-user credential profiles and the relayed
  sign-in (2026-10-13; #5 to #9). It assumes the owner's own network and a desktop on the
  coordinator's host: import-root grants, account creation and recovery, token rotation and
  certificate repair are desktop operations. A server has a public listener, no desktop on its
  host, and desktops that reach an `adad` they did not start. Proposed and confirmed by the owner
  the same day, with the choices at the end:
  - **A milestone after M4b**, M4d Headless server, on M4b's listener, accounts and sessions with
    no second scheme. It brings forward from M9 the Linux service packaging (a package and a
    systemd unit); M9 keeps installers and the rest. It builds no image: M5's guest image is a
    different thing, and a server image, if wanted, is M9's. M5 to M8 are unchanged.
  - **Start.** The same `adad` binary under a systemd unit, as its own OS account, with its state
    directory, the pinned engine (`linux/amd64` and `linux/arm64` are already in
    `engine/engine.json`) and the credential profiles on that machine; started at boot, restarted
    on failure, and left stopped when the owner stops it.
  - **The owner's channel is the socket, over SSH.** Access to the socket is the coordinator
    owner's identity (#6), so the socket stays owner-only and nothing else is given it: on a
    server the owner reaches it by SSH as the service account (an `adad` subcommand run under that
    account), and every desktop-channel operation of M4b moves there: account creation, enrollment
    codes, account recovery, import-root grants, token rotation, certificate repair. It works when
    HTTPS does not, and none of it moves to the network.
  - **A public listener, behind an access proxy.** The network listener stays a setting, off by
    default, with an explicit public mode. In M4d it runs only behind an access proxy the owner
    controls: `adad` listens where only the proxy can reach it, trusts forwarded headers only from
    the proxy's address, keeps its own authentication and rate limits (login and enrollment, per
    address and per account), and stays in public mode so the password fallback stays off and
    logins are passkeys only. The proxy terminates the public TLS, renews its own certificate,
    refuses public handshakes when it has no valid one, and is repaired through its own
    administration, not over public HTTPS. The configured external hostname is the passkey
    relying party ID and the exact configured external HTTPS origin, port included, is the one
    verified; the listener answers only login, enrollment and static assets without a session
    (#6). Direct public mode, `adad` itself on a public address with #8's DNS-01 certificate and
    its fail-closed renewal and repair through the owner's channel, waits for a decision of its
    own.
  - **The execution boundary before the first task.** A check runs the repository's code on the
    host, outside any backend sandbox and with network (M4.2), so a separate OS account per
    credential profile is not enough on its own: a check in that account could read that profile's
    login. Before a server runs any task, the owner's included, a boundary is shown by test for
    the engine, its CLIs, checks and their descendants: only the provider process receives the
    login it needs, and nothing a task starts can read the owner's socket, `adad`'s state, the TLS
    and DNS keys, or any credential profile. Where the host cannot provide it, `adad` refuses to
    start tasks. The mechanism is M4d's first slice; the VMware executor of M5 does not run on a
    typical VPS, and a KVM executor stays the plan's later QEMU adapter.
  - **Sign-in.** #7 holds unchanged: device codes and authorization codes the user copies into
    Ada. A provider whose CLI offers only a loopback callback is not available on a headless
    server until a flow is shown, per CLI version, to deliver the callback and to bind the
    intended user's own plan in that user's profile.
  - **Imports and previews.** A folder on a client computer is not on the server: remote imports
    use #5's server-side import roots, granted through the owner's channel, and the client's
    folder picker is not offered. Previews are not served on a public listener in M4d; the preview
    process never listens on a public interface.
  - **Desktops and editors that reach a server.** The desktop gains a setting naming a server. In
    that mode it opens the server's own origin in a window with no preload bridge and no access to
    the local pipe or its token: the window performs the passkey login, carries the session cookie
    and opens a same-origin event stream like any browser (#5), and `adad` validates the session
    and enforces #6's configured host, exact origin and JSON content type on every mutation. "Quit
    Ada and stop work" is not offered there: the window offers "Leave", and the owner stops a
    server through the owner's channel. M4c's editor clients stay local in M4d; reaching a server
    from an editor is an editor slice after M4d, in M4c's backlog entry.
  - **Messaging is outside M4d.** A chat or messaging integration would reach `adad` as an
    ordinary account through the API once it has an identity scoped for that, never through the
    socket.
  - **Evidence.** A real run on a Linux VM or server the owner provides: install; start at boot;
    an account created over SSH; passkey login and a task from a browser on another network and
    from a phone's browser; the desktop in server mode on Windows and Linux, and on macOS at the
    real-Mac gate; a second user with their own provider sign-in; account creation succeeding
    through the owner's channel and refused through the same owner's HTTPS session; reconnection
    after a dropped connection; and after a reboot, the coordinator serving without replaying an
    abandoned attempt. Testing starts on a local VM or a Linux machine the owner already runs,
    which costs nothing; a rented server is the owner's to provide.

  The owner's choices (owner action 14, 2026-11-23): M4d follows M4b; a public listener runs only
  behind an access proxy the owner controls, and direct public mode waits for a decision of its
  own; M4d's evidence is a gate of its own, not a lane of the v1 gate, so v1 does not wait for a
  server; and the evidence runs first on a local Linux VM or a Linux machine the owner already
  runs. Reason: what a server needs beyond M4b is who can reach the coordinator, what the owner
  can still do without a desktop, and what a task can reach on a host nobody watches; it lands
  best as one milestone on M4b's foundations rather than as options scattered through M4b.

- **2026-11-23, M4b in nine slices.** M4b is `docs/backlog.md`'s M4b.1 the execution boundary (a
  spike), M4b.2 accounts, credentials and sessions, M4b.3 the TLS listener from files, M4b.4 the
  browser UI, M4b.5 membership, permission decisions and the owner's stop, M4b.6 credential
  profiles and the relayed sign-in, M4b.7 import roots and the server-side chooser, M4b.8
  `home.adanext.si` and the DNS-01 client, and M4b.9 the fifth lane. The decisions of 2026-10-13
  and 2026-10-14 (#3 to #9) are its specification; this entry only orders them and records three
  points. First, the boundary goes first: the 2026-10-13 profile entry requires an execution
  boundary before a second user runs anything, and the 2026-10-20 entry extends it to checks, but
  which mechanism is open (a separate OS account per profile, an OS sandbox, or M5's VM executor),
  and on a Windows host each candidate may need administrator rights, a stored credential or a
  security setting, none of which Ada or an agent changes on the owner's computer. M4b.1 measures
  that without product code and ends in the owner's choice (owner action 15); only M4b.6 and the
  evidence wait for it, and the other slices proceed. Second, previews: the 2026-10-20 entry (M4
  in five slices) moved desktop previews to M5, so M4b would build a preview host with nothing to
  serve. The browser's preview host and its per-request check move to M5 with previews; #5's
  preview tests, the preview record and its certificate name move with them. Third, the owner's
  channel: every operation #5, #6 and #8 give to the desktop is a `/v1` route served only on the
  local pipe or socket, whose ownership is the owner's identity, so the desktop's settings and
  M4d's `adad` subcommand are both its clients (2026-11-23, #147). Reason: the boundary is the one
  point that can change what M4b can promise a second user, so it is settled before the slices
  that depend on it are built.

- **2026-11-23, M4b.2's credential defaults and library (#154).** The owner confirmed #6's
  defaults (owner action 9, "yes, confirm the defaults"): passkeys first; a password, Argon2id and
  at least 12 characters, only where the owner enables it for an account; sessions ending after 8
  idle hours or 7 days. The WebAuthn library is `github.com/go-webauthn/webauthn` v0.18.2, the
  newest stable release at least 14 days old (dependency pins above); `golang.org/x/crypto`
  v0.58.0 raises `golang.org/x/sys` to v0.49.0. Where #6 is silent, M4b.2 settles four points.
  - An account with history (memberships, tasks, snapshots, attempts, findings, reviews or
    secret-allowlist entries) cannot be removed, only disabled, so its records stay attributed.
    The owner account can be neither disabled nor removed.
  - An enrollment code is never stored in plain text, not even in the idempotency cache. A
    replayed request for one answers `code_shown`, and the owner issues a new code.
  - A disabled account's codes are refused until the owner enables it again. Turning a password
    off keeps the stored hash but refuses password logins.
  - Password checks take the same time whatever they meet: each holds its hashing slot until a
    deadline set when it is admitted, one hash at the current parameters later (measured once,
    before the first login, and then fixed), and a failure counts at that deadline, a disconnected
    client's included; only the network channel's shutdown ends the wait sooner. Every sign-in
    check (a password, a passkey assertion, an enrollment code, through to its commit) is admitted
    against the throttles before it runs and counts as a failure while it runs, so a second
    attempt overlapping one that may reach the limit waits as if it had failed.
  Reason: removal must not orphan another user's history, a code is a credential, and neither a
  response nor the throttle's timing may tell which accounts exist or how their passwords are
  stored.

- **2026-11-24, M4b.1: the owner chose the execution boundary (#156).** M4b.1's desk research
  found that the boundary the 2026-11-23 entry asks for (#147: "only the provider process
  receives the login it needs") cannot be met by any candidate. `hrn` starts the provider CLI,
  and the CLI runs the model's shell and file tools as its own children. No OS identity or
  sandbox around the CLI lets the CLI read its login while its children cannot. Only a CLI's own
  sandbox can narrow that, and not on native Windows. The owner answered on 2026-11-24:
  - **The guarantee, amended:** nothing a task starts can read another user's login, `adad`'s
    state, its pipe or socket and token, or the TLS and DNS keys. A user's own tasks (the agent's
    tools and checks included) may read that user's own login. This replaces the 2026-11-23
    entry's requirement on the boundary: the quoted sentence, the claim that an OS account per
    credential profile is "not enough on its own", and "or any credential profile", which now
    reads "another user's". The same promise changes in M4b.6's tests and M4d's first slice.
  - **The mechanism:** a separate OS account per user, which runs the engine, the CLIs and the
    checks of that user's tasks. The owner's own tasks move to an account of their own (for
    example `ada-owner`), not the owner's login. Otherwise a hostile repository in the owner's
    task could read every other user's profile. Two points stay open (owner action 16): whether a
    user with several credential profiles gets an account per profile, and whether the CLI gets an
    account of its own through a broker.
  - **On Windows:** the unelevated `adad` starts tasks with `CreateProcessWithLogonW`, which
    needs no privilege. Each account's password is kept DPAPI-encrypted under the owner's login.
    No service is installed. Creating the accounts stays the owner's step.

  The Windows probes that need no setup (W0, W6, W7) ran on the owner's Windows 11 PC
  (10.0.26200) the same day, with a scratch kit kept outside the repository.
  - **W0:** the Secondary Logon service that `CreateProcessWithLogonW` uses is present (demand
    start, LocalSystem). The stand-in ran unelevated, at Medium integrity, with Administrators
    for deny only.
  - **The setup:** a stand-in `adad` with fake state protected as `adad` protects its own (a
    protected DACL with the owner alone), an owner-only pipe and two fake profiles.
  - **The battery:** it opened each file and closed it without reading, and opened the owner's
    real `.claude` and `.codex` folders only as directories. It ran unconfined as a control, then
    in an AppContainer (W6) and under a restricted token at Low integrity (W7). Each run was
    inside a kill-on-close job, with a grandchild through a shell and a detached one.
  - **What both sandboxes kept out:** the fake state, the other profile, the pipe, the stand-in
    process and the owner's credential vault. Closing the job ended every descendant, and a
    breakaway from the job was refused.
  - **Why neither is a boundary:** both break the tools a task needs. Under W6, `node` and
    `claude` were not found (`codex` was not on the path even unconfined, so neither run tested
    it). Under W7, `git status` failed on the owner's `.gitconfig`.
  - **Escape channels:** unconfined, a task created a scheduled task that runs as the owner, and
    a WMI-created process that ran outside the job. So the account, not the job, is the boundary,
    and cancelling must not rely on the job alone. Under W7, both attempts failed before they
    reached the service: `schtasks` failed, and PowerShell could not start. A native COM caller
    was not tried, so W7's escape channels are untested, not refused.
  - **Loopback:** W6 could not reach a loopback listener of the stand-in, but W7 could. A second
    OS account is expected to reach loopback ports too (W1 will confirm it). So every listener of
    `adad` must authenticate each connection: the pipe does, and the TLS listener must (M4b.3).
  - **Cleanup:** everything the probes created on the system was deleted, and checked
    afterwards. That covers an AppContainer profile, the scratch state and profile folders, access
    entries and a Low label on them, one scheduled task and one marker file. The kit and its
    results are kept outside the repository.

  M4b.1 stays open. Still to come:
  - the account probes W1 to W5, once the owner has created two standard scratch accounts and
    their password files (owner action 16)
  - the Linux probes L0 to L5 on a machine the owner names
  - the owner's remaining questions (owner action 16)

  Reason: an identity boundary is the only candidate that closes every ambient channel at once,
  needs no driver or service on Windows, and is what M4d's server needs anyway. The narrower
  guarantee says what any candidate can actually show by test.

- **2026-11-24, M4b.3's listener details (#158).** These are the details the backlog entry left
  open, fixed so that M4b.4, M4b.5 and M4b.8 build on the same ones.
  - **Where things live.** `adad`'s configuration directory is `<state directory>/config`,
    owner-only like the store.
    - The setting is `config/listener.json`.
    - Each pair is `config/tls/pairs/<id>/cert.pem` and `key.pem`.
    - The pointer files `config/tls/current` and `config/tls/previous` each name a pair, and
      each is renamed into place.
    - An install from M4b.8 writes the same way.
  - **How the owner sets it up.** The desktop's main process opens two file dialogs, and the
    bridge sends their paths to `PUT /v1/listener/certificate`. The paths never reach the
    renderer. `adad` copies the pair into its own directory and leaves the source files alone.
  - **How the network refuses routes.** Every local route is in exactly one of three network
    lists, and a test keeps them complete.
    - The reads a membership allows, plus `GET /v1/capabilities` and the new `GET /v1/projects`.
    - Routes refused `local_only` for good: the owner's routes, the listener's, host paths and
      `GET /v1/experience`.
    - Routes refused `not_on_network` until a later slice moves them: every write, and
      `GET /v1/projects/{id}/drift`, whose blockers can name the checkout's absolute host path.
  - **The certificate's name is checked too.** It must name the configured host, or the
    listener stays off with `certificate_name`.
  - **The shared UI** comes from `adad`'s `-ui` directory, by default `ui` beside the
    executable. Without it, the listener serves the API alone.

  Reason: the backlog fixed what the listener must refuse, not where its files live or how a
  refused route answers. Fixing them once keeps the next slices from choosing again.

- **2026-11-25, M4b.4's browser shell (#160).** These are the choices M4b.4 made where the
  backlog left one.
  - **Which adapter.** `AdaClient` carries a `channel`, `desktop` or `network`. `main.tsx` picks
    the bridge adapter when the preload bridge exists, and the HTTPS adapter otherwise.
    - In the HTTPS adapter, the owner channel's methods answer `local_only` without a request.
    - In the bridge, the network's sign-in methods answer `network_only`.
  - **What the browser shows.**
    - It first asks for the signed-in account; without one it shows the sign-in page.
    - It shows no experience card and makes no experience request.
    - It offers no import, accounts, network access, or quitting the coordinator.
    - Creating and starting a task are hidden until M4b.5 opens them for the owner. The other
      writes stay visible, and their `not_on_network` refusal is shown as any refusal is.
  - **Both shells' navigation** reads `GET /v1/projects`, so a project with no task yet is
    listed too.
  - **A session that ends, or changes in another tab, reloads the page.** That happens on a
    signed-in request answered `401`, and on a focus check that finds another account. The
    reload ends every request, stream and dialog at once, so nothing from the old session
    outlives it.
  - **The browser end-to-end test** drives Playwright's Chromium, which CI installs in one step
    before `scripts/check.sh`. It signs in with a passkey through Chromium's virtual
    authenticator.

  Reason: a channel the UI can ask about keeps the desktop unchanged while the browser hides
  what the network refuses for good.

- **2026-11-25, M4b.5: what needs a permission decision (#163).** #7 says a start needs its
  actor's decision when its scope exceeds "the project's default", but no project had a default.
  The owner chose a default mode per project, from among the options offered (2026-11-25,
  "Per-project default").
  - **The default mode.** Each project has one (`readonly` < `auto` < `yolo`), which the owner
    sets through the owner's channel. Existing and newly imported projects start at `readonly`.
  - **When a start needs a decision.** It needs one when its mode ranks above the project's
    default, judged at the claim as #7 says. Lowering the default cancels nothing; the pending
    attempts are judged again at their claim.
  - **Network access.** A start carries no separate network setting, so #7's network binding is
    the mode, until starts carry one.
  - **The bindings this slice fixed:**
    - the snapshot is the task's snapshot id, which pins its content, since snapshot rows never
      change
    - the workspace is the attempt's executor, the only workspace identity that exists before the
      claim
    - the policy version is a constant in code, now 1
  - **A removal records #3's two reasons:**
    - "membership revoked" on an attempt that was waiting for a decision, which also gets a deny
    - "actor removed from the project" on the others
  - **Demoting the last owner** is refused, as removing them is.

  Reason: a per-project default lets the owner trust a project with write runs without making
  every start wait, while a new project stays readonly until the owner says otherwise.

- **2026-11-26, M4b.7: import roots and the race the chooser accepts (#166).** The chooser
  checks every path statically. It refuses:
  - `..`, an absolute path, a drive, a UNC or device path, NUL and reserved names
  - a link or junction anywhere on the walked path
  - a `.git` pointer, common directory, alternates or included config that leaves the root
  - a remote (mapped) or missing volume

  It walks by opened handles without following links, and compares directories by their
  identity. A chooser project keeps its root as a boundary for every later read.

  A narrower limit remains. A process on the host that can write below a root can swap a folder
  between Ada's check and git's read, and so redirect what a browser user sees to other files the
  owner's account can read. Git cannot be bound to an opened directory handle, so Ada cannot close
  this race.

  On 2026-11-25 the owner chose to refuse any root other accounts could write to. On 2026-11-26
  the owner reversed that, accepting the race. Windows gives every signed-in account Modify on
  data drives such as `E:\`, so that rule asked for permission work on every granted folder. The
  owner wants none, and it would also stop the agent sandboxes that write there.

  Reason: a grant is given only to people the owner invites. The race needs a process already
  running on the host to win a window of milliseconds during one of their inspections. Closing it
  properly means copying each chosen folder before git reads it, or running `adad` and its roots
  inside Linux (M4d); either is left for when Ada serves people the owner trusts less.

  Open for M4b.6: with M4b.1's choice of a Windows account per Ada user, those accounts would also
  get Modify on `E:\`'s folders through Authenticated Users, which weakens the boundary they are
  meant to give. Whether other users' tasks run in such accounts or in Linux containers is to be
  settled before M4b.6.

- **2026-12-01, M4b.8's issuance details (#178).** These are the details #8 and the backlog entry
  left open.
  - **The token arrives as a file,** like the certificate.
    - The desktop's main process opens the dialog. The path goes to `PUT /v1/listener/dns-token`
      and never reaches the renderer.
    - `adad` copies the trimmed token, 20 to 200 characters of `[A-Za-z0-9_-]`, owner-only to
      `config/acme/cloudflare.token`.
    - The owner also types the zone id, 32 hex characters. A token scoped to the zone's DNS cannot
      look the zone up, and the client makes no call other than the challenge record's list,
      create and delete.
  - **ACME** uses `golang.org/x/crypto/acme`, already a dependency.
    - The account key and each certificate's key are ECDSA P-256.
    - The account key lives in `config/acme/account.key`, owner-only.
    - The issued pair is installed through M4b.3's pair store and pointer files.
  - **Propagation.** After the create call, `adad` waits, at most 2 minutes, until a lookup of the
    challenge name through `1.1.1.1` returns the TXT value. Only then is the challenge accepted.
  - **State.** The challenge intents are a store table (migration 0017). The renewal state lives
    in `config/acme/state.json`: last success, last failure, backoff and next try. A restart keeps
    the backoff and the failure's notice.
  - **Notices** have a kind, a time, the failed step, the next retry and a message:
    - `renewal_failed`, from the failure until the next success, or until a valid pair that is
      not yet due is installed from files, which also clears the stored failure (a
      `token_refused` one too, so a broken token shows again at renewal) but keeps the backoff
      level;
    - `expiry_warning`, from 14 days before expiry;
    - `cleanup_pending`, while an intent stays open. A tried intent is also held off in memory
      until its next retry, with the backoff still growing, so a store that refuses writes cannot
      make cleanup repeat every second;
    - `foreign_record`, a TXT value no intent holds. The challenge name is listed at start and
      again hourly while one is noted, so the notice survives a restart and clears once the
      record is gone;
    - `token_refused`, a token file that could not be used: readable by others, missing, or not
      a token.

    They reach the desktop through `GET /v1/listener`, and the owner's web session through
    `GET /v1/account`.
  - **Background reads.** A request with `Ada-Poll: 1` is served without touching the session's
    last use, so an open page reading every minute still lets the session end after 8 idle hours.
    The header can only withhold that refresh.

    On 2026-12-21 the owner chose that this holds while a task runs too (#180). The browser client
    sends the header on every read but one: the account read it makes when the page opens, when
    the person returns to it, and at most once a minute while they click, tap, type or scroll. An
    event stream never counts as a use: a browser reopens a dropped one by itself and cannot add a
    header to it. The task keeps running when the session ends.
  - **Waits.** No wait in the issuer is longer than an hour. A long timer stops counting while a
    host sleeps, so the loop reads the clock again at least hourly.
  - **A renamed host.** An intent for a host name that is no longer configured stays open with no
    call made. The client touches only the current host's challenge record, so its
    `cleanup_pending` notice names the record for the owner to delete at the DNS provider. It
    closes by itself if that name comes back. Intents also record their zone, so an intent left in
    an earlier zone is set aside the same way. Only the provider's own record-missing answer counts
    as a confirmed deletion, not any 404.
  - **Short certificates.** #8's rule, read exactly: a lifetime of 60 days or more renews 30 days
    before expiry, so a 90-day certificate renews at day 60. A shorter one renews at the earlier of
    that and half its lifetime. When 30 days before expiry falls before the start, it renews at
    half the lifetime, so a 6-day certificate renews at day 3.

  Reason: keeping the token out of the renderer follows the certificate install of M4b.3. The zone
  id avoids widening the token or the client's calls. A durable backoff keeps a restart from
  turning a failing renewal into a burst of orders against Let's Encrypt's limits.

- **2026-12-04, M4c in five slices (#91).** M4c is `docs/backlog.md`'s M4c.1 the shared Node
  client, M4c.2 the extension and `adad`, M4c.3 the webview and the third adapter, M4c.4 workspace
  actions, and M4c.5 changes in the editor's diff view. The decision of 2026-10-18 is its
  specification. M4's code is merged and only its Ubuntu demonstration waits for owner action 13,
  so M4c starts now, before that demonstration; this amends the "after M4" of 2026-10-18, whose
  reason (a real workflow, diff and review to show) already holds. This entry orders the slices
  and settles five points the earlier entries and the backlog's old M4c bullet left open.
  - **Finding `adad`.** The old bullet had the extension find `adad` from the installed desktop
    app, but there is no installer before M9. Until then the extension connects to an `adad`
    already running at the user's endpoint, and otherwise starts the binary that the setting
    `adanext.coordinatorPath` names (or `ADANEXT_ADAD`, as the desktop reads it), with no fallback
    beside any other program. The setting is application-scoped and read from the user's own
    value, so neither a workspace nor a remote host can set it: a repository a user opens must
    never choose which program the extension starts. `adad` starts in its state directory, never
    in the user's checkout. Finding the installed app joins M9's installers.
  - **Local only.** The extension runs on the user's machine (`extensionKind: ["ui"]`) and offers
    only `file` workspace folders, so a remote, WSL or virtual window does not reach an `adad`
    elsewhere; that stays an editor slice after M4d (2026-11-23). In Restricted Mode it shows tasks
    but refuses import and start.
  - **What the editor serves.** An explicit allowlist of the dispatcher's methods (the backlog's
    M4c section): the workspace's reads and writes, task starts and permission decisions, and the
    accounts list, which the UI reads only for the owner's id that a decision's Allow needs, as in
    the desktop. Stopping `adad`, import roots, membership, the account and enrollment writes,
    sessions, the listener and the DNS token stay in the desktop app, which owns "Quit Ada and
    stop work". The list narrows what the editor offers; authorization stays `adad`'s, since any process of the user holding the endpoint
    token can call its local routes. The UI gets a third channel, `"editor"`, signed in like the
    desktop and without the owner's controls. A path enters only through a quick pick of an open
    workspace folder on the extension's Node side, as through main's dialog in the desktop
    (2026-10-20).
  - **The diff's left side.** `adad` reads a task's files only at its agent-changes commit, and
    its patches are capped, so M4c.5 adds a read at the attempt's imported-changes commit (the
    `base` of a task's changes), on the same route and under the same membership check and limits.
  - **Tests and packaging.** The extension is tested in VS Code's extension test host against a
    real `adad` and the fake engine, with the test host's VS Code and every tool pinned exactly,
    one worker, and xvfb on Linux CI; `engines.vscode` is a minimum, not a pin, so the `.vsix`
    installs on later versions. M4c builds a `.vsix` that carries the UI bundle and the shared
    client, and installs it locally. Publishing to a marketplace needs a publisher account and is
    a release step for later, not part of M4c.
  Reason: each slice can be checked on its own, the shared package lands before a second client
  uses it, and the binary a repository cannot choose, the local-only window and the owner's
  controls kept in the desktop keep the editor from widening what a local client can do.
- **2026-12-04, M4c.1: a relative `ADANEXT_ADAD` is refused (#195).** The desktop used to spawn
  whatever `ADANEXT_ADAD` named, a bare `adad` included, which the platform then looked up on PATH
  or in the working directory. The shared client now takes only an absolute binary (on Windows a
  drive path), so the desktop refuses a relative `ADANEXT_ADAD` at startup, shows the reason in an
  error dialog and quits; unset, it still starts the `adad` beside its own executable. The stop
  latch moved into the dispatcher keyed by the caller, as the slice says, and a drop (a reload)
  keeps it. Reason: the binary a client starts is never one the working directory can choose
  (the M4c entry above), and an error on screen beats a window that never opens.
- **2026-12-04, M4c.2: which adad the extension starts, and requests only over the endpoint
  (#199).** The user's own `adanext.coordinatorPath` comes before `ADANEXT_ADAD`, since the
  setting is what the extension's users set; a value that is not an absolute path is "not found"
  and never a reason to try the other. A running `adad` at the user's endpoint is used without
  looking for any binary, so `client-node` now finds the endpoint from the state directory and
  name alone (`coordinatorLocation`). VS Code's extension host routes HTTP requests through its
  own proxy agent, which dropped the client's authenticated connection: a request from the
  extension went over TCP to whatever listened on localhost port 80, skipping the endpoint's
  handshake. Every request of the shared client now goes through an agent whose connections are
  the endpoint's, and a request handed any other connection is destroyed before a byte is
  written. Reason: a local client must never send the owner's calls to, or trust answers from,
  anything but the `adad` that proved itself on the user's endpoint.
- **2026-12-04, M4c.3: the webview's page, Restricted Mode and the shared bridge API (#201).**
  The page's policy is `default-src 'none'`, scripts under a per-page nonce, styles, fonts and
  images (and `data:` images) from the webview's resource source, `base-uri` from that source too
  (the built page's `base-uri 'none'` would ignore the `<base>` the backlog asks for), forms and
  objects refused, no `connect-src`. VS Code gives that source as `'self'` and a host pattern; any
  other keyword or a `;` in it is refused rather than written into the policy. The panel keeps its
  page while hidden (`retainContextWhenHidden`): a torn-down page would reload with new
  subscription ids while the old page's streams stayed open; a page reloaded inside the panel
  posts `loaded` first, and the panel closes the streams the page before it opened and drops
  that page's answers still in flight, since each page numbers its calls from 1. In Restricted
  Mode the panel refuses, before the dispatcher, the import calls (`chooseFolder`, `inspectFolder`,
  `importFolder`, `snapshot`) and everything that starts an engine run: `start`, `refine` (a new
  attempt) and a `decide` that allows a waiting start (a deny still passes), as `package.json`
  declares since M4c.2; the panel is the first place those can come from. The desktop preload's `createApi` moves to `ui/src/client/adapters/bridgeApi.ts`, so
  the preload and the webview adapter build the same BridgeApi over their own channel. The host
  tests look inside the page through a probe script that the extension accepts only in VS Code's
  test mode; it is never part of a page outside the test host. Reason: the editor's page holds
  nothing an injected script could use, and it gets the same calls and checks as the desktop's.
- **2026-12-05, M4c.4: the palette's start, the status bar's task and the open task (#204).**
  The palette's commands ("Ada: Start a task", "Cancel a task", "Follow a task") and the status
  bar's task reach `adad` through a dispatcher of the extension's own with the editor's
  allowlist, so they get the same checks as the panel. "Start a task" offers the tasks in
  `ready`; creating a task and marking it ready stay in the panel. Its mode pick lists only the
  modes the backend a start would use offers (the UI's default backend), readonly first and
  preselected; a pick never preselects yolo, and since a quick pick may still land on an item by
  the keyboard alone, a palette start with yolo asks once more in a modal warning. In Restricted
  Mode "Start a task" is refused before any call; cancelling and following stay offered. The
  status bar follows the task the user last started, refined or cancelled (from the panel or the
  palette), followed or opened in the panel, and reads it again after the panel's other writes
  (ready, accept, a decision, a finding), which add no event to its attempt's stream: the page
  tells the extension the task it opened as
  `{type: "opened", taskId}` through `AdaClient.taskOpened`, which only the webview adapter
  implements. Each event of the task's attempt, and each reconnection, reads the task again; a
  burst of events costs one more read. The panel's folder chooser is a quick pick of the
  workspace's local `file` folders (a network share's has an authority and is left out), the first
  one preselected; a workspace with none is refused with a
  message and no pick. Reason: the palette offers what the panel offers, with no new way for a
  path or a mode to enter.

- **2026-12-05, M4c.5: the base read and what the diff view opens (#206).** `GET
  /v1/tasks/{id}/files` takes `at=base` and no other value: it reads the path at the newest
  changed attempt's imported-changes commit, the `base` the changes route diffs from, through the
  same membership check, limits and handler as the read at the agent-changes commit; any other
  `at`, or `at` given twice, is a 400 before the clone is read. The dispatcher's `files` takes a
  third argument, `"base"`, and nothing else. "Ada: Show a task's changes" offers the tasks whose
  attempt has an agent-changes commit, the followed one preselected, and opens VS Code's own
  multi-file diff view (`vscode.changes`), one entry per file: an edit between its two sides, a
  rename between its old and new paths, an added or deleted file against an empty side. Both sides
  come from a read-only file system on its own scheme, `ada-changes`, registered with `isReadonly`
  and refusing every write itself; a side's URI names the task, the side, the commit and the path,
  and a read that answers another commit (the task moved on, by a refine) is refused, so a diff
  never mixes two attempts. Every side is read before the view opens (four files at a time, under
  a progress notice), so a file over the files route's 1 MiB read limit is named, not opened; so
  are a file git marks binary, a symbolic link or submodule (their content is a target or a
  commit, not a file's bytes) and a path that is not UTF-8 (the route takes a UTF-8 path). What a
  commit gave is kept, up to 64 MiB, since a commit never changes, and two reads of one side at
  once share one request. A notice names a file or the task as plain text: a control or format
  character shows as `<U+XXXX>`, and `](` is broken apart, since VS Code renders `[text](link)` in
  a notice as a link and a file name is the agent's text. The palette is the only way in for now;
  the panel's review is unchanged. Reason: the backlog's M4c.5, with the editor showing only what
  `adad` serves.
- **2026-12-07, M4e: the JetBrains plugin in five slices (#92).**

  M4e is `docs/backlog.md`'s five slices:
  - M4e.1, the Kotlin client and its build;
  - M4e.2, the plugin and `adad`;
  - M4e.3, the tool window and the page;
  - M4e.4, project actions;
  - M4e.5, changes in the IDE's diff view.

  The decision of 2026-10-18 put JetBrains after the VS Code extension. M4c is verified (above), so
  the JetBrains half starts now as a milestone of its own. It does not wait for M4d, whose server
  reach stays an editor slice after M4d for both IDEs. This entry settles the points the 2026-10-18
  entry and #92 left open.
  - **A Kotlin client, held to one contract with the Node one.** An IntelliJ-based IDE gives a
    plugin no Node runtime it can count on, so the plugin cannot run `client-node/`. Its client is a
    Kotlin port of what the editor uses: the location, the endpoint, the token checks, the
    `ADANEXT1` handshake, the calls, the event stream and the dispatcher.
    - A loopback TCP bridge to `adad` is ruled out: it would serve the owner's calls to any local
      process without the handshake, which is what M4c.2 closed.
    - `clients/editor-contract.json` holds the editor's methods and ordered scenarios from named
      callers. Each step gives either its local answer (a refusal, a chosen folder's handle) or the
      full request it becomes, headers included. Both clients' tests run it, so they cannot drift
      apart unseen.
    - The allowlist is M4c's, unchanged. Each project window is its own caller, so one project's
      folder handles, streams and trust never serve another.
  - **Finding `adad`.** The rule is M4c's: a running `adad` at the user's endpoint first; then the
    binary that the user's own setting names, or `ADANEXT_ADAD`; no fallback beside the IDE.
    - Only a drive path on Windows, and an absolute path elsewhere, counts. A set value that does
      not count is "not found", never a reason to try the next (M4c.2).
    - Only absence permits a launch: a failed handshake is reported, never followed by a start.
    - The setting is application-level, so a project cannot set it, and it is never synced
      (`RoamingType.DISABLED`), so a path from another machine never arrives.
    - `adad` starts in its state directory and is never stopped by the plugin.
  - **Local only.** The plugin neither probes nor starts anything in a remote development backend
    or its thin client. It offers no root that is virtual or under a UNC or WSL path, and in a
    project the IDE has not trusted it refuses import and start, as VS Code's Restricted Mode does.
    A mapped network drive is a drive path: it is offered as in the desktop and VS Code, and `adad`'s
    own rules for an imported folder apply. M4e does not add a volume check that the other clients
    lack.
  - **The page.** The shared UI runs in the IDE's embedded browser (JCEF) on the `"editor"`
    channel, with M4c.3's message protocol, page lifecycle and policy, and holds no token.
    - The plugin serves the bundled UI at one `https` origin, a secure context, and refuses every
      other load itself, so the page has no network even if its policy failed. It also refuses
      navigation away from the page, pop-ups and external links.
    - It takes bridge messages only from the top-level document it loaded.
    - Where the embedded browser is unavailable, the tool window says so and the actions still
      work.
  - **Tests and packaging.** The client is tested with plain JVM tests against a real `adad` and
    the fake engine, built by `scripts/test-jetbrains.sh` as `scripts/test-vscode.sh` builds them.
    The plugin is tested in a real IDE with JetBrains' Starter and Driver framework, which does not
    run headless, so the runs are under Xvfb on Linux CI.
    - The verified target is the pinned IDE; `since-build` is a minimum, as `engines.vscode` is,
      and M4e claims no IDE its tests did not run.
    - The Gradle wrapper and every dependency are checksum-verified, as the npm lockfiles are, and
      JDK 21 is pinned by distribution and version.
    - M4e builds a local plugin `.zip`, checked by the Plugin Verifier against the pinned IDE.
    - Publishing to the JetBrains Marketplace needs a vendor account, so it is a release step for
      later, not part of M4e.
  - **Windows before a merge.** Pull requests run on Ubuntu only, so every M4e slice also runs on
    `windows-latest` before it merges. The run comes from a throwaway `diag/<slice>` branch that
    adds its own on-push workflow, a copy of CI's check job with its pinned setup steps, and is
    never merged. That way a Windows-only failure shows
    before the merge, not on `main` (#209).
  - **Risk first.** M4e.1 carries the JVM's side of the Windows named pipe: synchronous handles,
    one request per connection, and an event stream beside calls. M4e.2 carries the Starter runs
    on CI. If JCEF does not render under Xvfb, M4e.3 stops and reports rather than dropping the
    panel's tests.

  Reason: the IDE gets the editor's methods and nothing more, through a client that is checked
  against the same cases as the Node one. Nothing a project or a synced setting holds can choose
  what the plugin starts.
- **2026-12-11, M4e.2: the remote development IDE tests need a JetBrains licence (#92, PR #222).**
  The 2026-12-07 entry planned every plugin IDE test under Xvfb on Linux CI. The two split-mode
  tests (backend and thin client) cannot run there.
  - **Why.** The thin client shows a modal activation dialog on a machine without a JetBrains
    licence. The plugin itself works there (the status bar reads "Ada: Local only"), but the dialog
    keeps Starter's Driver off the IDE until the run times out. This was seen on `ubuntu-latest`
    and in a local Linux container. A machine with a licence shows no dialog. The IDE on its own
    needs no licence, so the other IDE tests still run on CI.
  - CI cannot hold a paid licence, and the activation check is not to be worked around.
  - **What changes.** The two tests run only with `ADANEXT_JETBRAINS_REMOTE=1`, on a machine with a
    licence, never in CI. `scripts/test-jetbrains.sh` says so when it skips them.
  - **What CI covers instead.** JVM tests of the attempt itself (`Connector`):
    - a backend or thin-client product mode reads as remote, with no probe, binary lookup or launch;
    - the widget connects on creation only while the status reads "Checking", joining any attempt
      already running.

    What is left only to the opt-in run is the platform reporting its product mode, and the
    plugin loading in each role.

  Reason: the criterion stays tested in a real IDE wherever a licence exists, and CI tests
  everything the plugin decides without one.

- **2026-12-19, M4.7: task usage from final results only (#235).** Usage is recorded per attempt
  from the engine's final result, as a compact projection written with the result event; the engine
  pin does not move. Per-call `usage` events cannot prove complete totals and are never added to
  results. Missing evidence stays unknown, older records are read conservatively and never
  rewritten, a task total needs every attempt's value and distinct run ids, and history covers the
  tasks this coordinator records for projects the reader can access. The person's own engine run
  records stay with M6 (2026-10-16). The work was first done on 2026-11-23 and kept uncommitted;
  its migration takes 0018, the next free number, since 0014 to 0017 shipped meanwhile.
  Reason: useful visibility now, without inventing provider billing or importing unrelated run
  records.
- **2026-12-21, M4e.3: how the tool window holds the page (#92).**
  - **The origin** is `https://ada-panel.invalid`: a secure context, on a reserved name that never
    resolves. The plugin answers a GET of a bundled file there and cancels every other request, so
    the page has no network even without its policy. The policy is M4c.3's and is sent twice, as the
    page's `<meta>` and as a header, under a new nonce at each load.
    - WebSockets do not pass through the browser's resource handler; the page's policy alone refuses
      them (no `connect-src`).
  - **The bridge.** The page finds the plugin by a query function of its own name, `adanextQuery`,
    where VS Code gives `acquireVsCodeApi`. The browser puts that function in every frame it holds,
    so the plugin checks each message's sender: the top document at the page's exact address.
  - **Order.** The page's messages are read in the order it sent them. A subscription, its end and a
    reload's cleanup run one at a time, so none overtakes another; the other calls run beside them.
    Both pages of a reload number their calls from 1, so the page names itself in `loaded` (a
    random id) and the plugin puts that name on each answer; the page drops an answer named for
    another. That holds whatever the order in which the browser reports a navigation and the page's
    messages, which the plugin does not rely on. VS Code's panel names the page the
    same way since 2026-12-24 (#263). A closed panel's calls still queued never reach `adad`.
  - **Untrusted projects** are refused what M4c.3 lists, with trust read at each call: trusting the
    project takes effect without a reload.
  - **Ubuntu 24.04** refuses the user namespaces that the sandbox of the IDE's browser needs, unless a
    profile allows them. The IDE then suspends its browser: the tool window shows its notice, "Embedded
    Browser is suspended", with a button to enable it. The plugin adds nothing and never turns the
    sandbox off. CI allows the namespaces on its Linux machine, so the tests run with the sandbox on.
  - **The tests' view of the page** exists only while the IDE runs in its own integration-test mode;
    the probe's script is in the tests and never in the `.zip`. The test build of `adad` can hold one
    request and list its open event streams (`ADANEXT_TEST_CONTROL`), so a late answer and a stream
    left behind are seen rather than timed.
- **2026-12-21, M4e.4: how the IDE's actions work (#92).**
  - **The pickers** are the IDE's own chooser popups: type to filter, Escape to leave. The task pick
    preselects nothing, so Enter alone starts or cancels nothing; the mode pick preselects readonly.
    On Linux an opened popup is sent an empty text input, which the IDE's filter answers by selecting
    the first row; the plugin takes that selection back.
  - **The second question for yolo** has Cancel as its default button.
  - **One dispatcher per project** serves the actions and the followed task, apart from the panel's,
    so they work with the tool window closed or without the embedded browser.
  - **The folder popup** lists the project's content roots on the local file system. A root whose
    path starts with two separators (a share, WSL among them) is never listed.
  - **The status bar** shows the followed task while `adad` is connected, where a click opens the
    tool window; without a followed task or a connection it stays M4e.2's.
  - **Text from an agent** (a task's title) is shown as inert text: control and format characters as
    `<U+XXXX>`, and markup escaped wherever the IDE would render it.
  - **Threads.** No action waits on the IDE's event thread, and the page's messages never wait on
    `adad`: a followed task's earlier stream is closed on the follower's own thread. A popup or
    dialog that fails to open answers "nothing chosen", so the action that asked never waits.
  - **The tests' view of the actions** goes further than the page's probe (M4e.3): it runs an
    action by its id, reads the open popup and the notices, and presses a modal's button by its
    text. It ships in the `.zip` like the probe and, like it, exists only while the IDE runs in its
    own integration-test mode (`idea.is.integration.test`); a shipped IDE never has it. So does a
    clock offset for the panel's folder choices, which lets the tests see a choice expire.
- **2026-12-21, M4e.5: the diff view's sides (#92).**
  - **Read before the view opens.** Each side is read in full, four files at a time, and the view
    opens on bytes in memory. Reading stops at the first group of four files that takes what is
    kept past 64 MiB; the remaining files are named. The sides' documents are built off the IDE's
    event thread, and only the view opens there.
  - **Nothing on disk.** The IDE takes a file's type from its name alone, and no path on disk is
    read or written: an archive or a type the IDE decompiles, which it would open from a
    temporary copy, shows as of an unknown type, in memory.
  - **The view** is the IDE's own, one entry per file, each side read-only.
  - **A whole set or nothing.** One side answered at a newer commit than asked leaves the whole set
    unopened, each file named: a deleted file reads only its base, which both attempts share, and
    would otherwise still open from the attempt the task has left.
  - **What the IDE test reaches.** It covers the edit, the addition, the deletion, the rename, the
    binary file, the file over the read limit, a format character in a name, an archive and a class
    file kept in memory, the followed task's preselection, a refine between two reads, the
    read-only sides, a submodule and the unchanged checkout. A name with markup, a name that is not
    UTF-8 and a symbolic link cannot all be written on Windows or macOS, so the IDE test checks them
    on Linux only, where CI runs it.

- **2026-12-21, a path import accepts a mapped network drive, an import root refuses one (#216).**
  The owner keeps the difference.
  - **A path import is the owner's own choice on their own PC.** `/v1/projects/inspect` and
    `/v1/projects` are never served on the network. A mapped drive is one the person has already
    connected, unlike a `\\server\share` path, which stays refused because opening it can send
    their Windows credentials to that server.
  - **An import root is a grant to other people**, who browse it from another machine. It stays
    limited to local volumes.
  - **The cost is speed.** Git checks many files, which is slow over a network, so importing and
    snapshotting such a project can be slow. Ada's own clone and worktrees stay in its state
    directory.

  Reason: refusing would shut out people whose repositories live on such a drive, for little
  security gain.
- **2026-12-23, VS Code's diff view opens a whole set or nothing (#264).** The owner chose the rule
  the JetBrains plugin has (M4e.5): once one side answers a newer attempt, no file of the set opens
  and each is named. A deleted file has only its base side, which every attempt of the task shares,
  so its URI also names the agent-changes commit it was listed with. The side is refused once that
  is no longer the task's newest, in a window that reads an earlier set again too. What a window has
  read stays readable there while it is kept (64 MiB in all), so after a refine a larger set that is
  still open can show some of its files and refuse others. In both editors a file that is not found
  is checked against the task's root folder, which names the newest commit: a newer attempt may have
  removed it. The JetBrains plugin, which reads a set once and keeps it in memory, checks its deleted
  files the same way, once after the whole set is read (#280).
- **2026-12-24, the JetBrains plugin notices that `adad` stopped, and starts it again only when asked (#262).**
  - **Noticing.** A call that cannot reach `adad`, or an event stream that cannot open again, marks the
    connection lost: the status bar says "Ada: Disconnected" and an open page gets a bar with "Try
    again". There is no poll of its own, so an IDE that shows no page and follows no task notices when
    Ada is next used there. An answer counts only when the status has not changed since its call was
    sent.
  - **Starting it again** takes the user: a click on the status bar, "Try again", an action in the Ada
    menu, or a changed coordinator path. The rule is the start-up one: a running `adad` first, else the
    binary the setting names. An action starts it with its first call only.
  - **Everything else only looks:** a project or a tool window that opens, an action's later calls and
    the followed task's reads, which go on every five seconds. They would otherwise undo "Quit Ada and
    stop work". They do find an `adad` that something else started. A project that opens asks nothing
    while the connection holds.
  - **The page** stays as it is, with what the user typed in it. The tool window looks for `adad` before
    it loads the page, and shows a note with "Try again" in its place when there is none.
- **2026-12-24, a snapshot tries once more by itself when the repository changes under it (#265).** An
  IDE saves its own files, such as `.idea/*.xml`, when it likes, and a project that does not ignore
  them could fail its snapshot for that. The second try starts from the beginning and takes the
  repository as it is by then, the chosen files included. It can refuse for a reason of its own, such
  as a merge now in progress. If the repository changes again, the answer is still 409
  `source_changed` and nothing is stored. An editor waits 30 seconds for the answer, so there is no
  second try when the first took 10 seconds or more, and one still waiting for git 25 seconds after
  the first began gives up and answers `source_changed` too. The fingerprint still covers every
  untracked file, so the rule for what makes a snapshot consistent has not changed.

## Owner actions pending

1. ~~Create the repository~~ (done by the owner, 2026-10-11).
2. ~~Rename the repository~~ (done by the owner, 2026-10-13). Runners: none here, since the
   repository is public and runs on GitHub's runners (decisions log, 2026-10-13); the owner
   merges infra #61 and follows its steps to retire the `lab-ada-os` scale set created by
   infra #55.
3. Decide whether Harness `antigravity-cli` lands through a reviewed pull request.
4. Confirm the owner-decisions table in `docs/plan.md` section 1 and the amendments of 2026-10-13
   in the decisions log.
5. Before M5: approve installing Packer and its VMware plugin at pinned versions, and choose the
   VM storage drive.
6. ~~Branch protection for `main`~~ (done 2026-10-14: the ruleset "main: pull requests only,
   CI green, merge commits" refuses deletion and force pushes and requires a pull request and the
   `check (ubuntu-latest)` status; "release tags: immutable" protects `v*` tags).
7. For M4b: a Cloudflare API token with `Zone > DNS > Edit` on `adanext.si` alone, kept in
   `adad`'s configuration and never in a repository, and two DNS-only records on the same
   private address: `home.adanext.si` and `preview.home.adanext.si` (the preview host, decisions
   log, 2026-10-14, #5; the preview record is needed only with M5, decisions log, 2026-11-23).
8. Now that the repository is public: say which machine details and local paths leave
   `docs/plan.md` (section 8's availability snapshot) and this file (the VMware host table).
   Suggested: the provider sign-in states and the local paths go; the hardware stays.
9. ~~Confirm the M4b credential defaults (decisions log, 2026-10-14, #6): passkeys first, a
   password only where the owner enables it per account, sessions idle 8 hours and absolute 7
   days~~ (confirmed by the owner, 2026-11-23; decisions log, M4b.2's credential defaults).
10. Confirm which providers M4b relays first (decisions log, 2026-10-14, #7). Suggested: Codex
    and Claude, the two plans in use, each relayed only if its CLI offers a sign-in without a
    loopback callback when M4b starts; the others desktop-only.
11. When creating the Cloudflare token of item 7 (decisions log, 2026-10-14, #8): set an expiry
    (suggested one year) and say whether to restrict it to the home's public address, which
    breaks renewal whenever that address changes.
12. Confirm or reject the proposal of 2026-10-14 in the decisions log: a successful result
    followed by a forced termination (a slow exit, or a cancel or a Stop the engine does not
    answer by exiting) goes to `recovery_required` with the result kept, until a reconcile flow
    exists; a cancel or a Stop the engine answers by exiting naturally ends the task `canceled`
    with the result kept.
13. For M4.5 (decisions log, 2026-10-20), the Ubuntu demonstration: an Ubuntu machine with a
    desktop session (or xvfb) where Ada's desktop app can open, with Go and Node as pinned, git,
    a Harness checkout for `scripts/build-engine.sh`, and a claude or codex CLI signed in there on
    the owner's plan. Say which machine. Before the run, the CLI's own status command (`claude
    auth status` or `codex login status`) must show a plan sign-in, not an API key, and its
    settings no `apiKeyHelper` or key in `env`; `scripts/live-demo.sh` checks both through
    `cmd/ada-live -preflight-only` and refuses otherwise. The command is in the M4.5 section above.
14. ~~Confirm the proposal of 2026-11-23 (#147): `adad` as a headless server on a Linux VM or
    VPS~~ (confirmed by the owner, 2026-11-23, with the choices in the decisions log: M4d after
    M4b, behind an access proxy first, a gate of its own, a local VM or Linux machine first).
15. ~~For M4b (decisions log, 2026-11-23, M4b in nine slices): after M4b.1 records its findings,
    choose the execution boundary for a second user's tasks (a separate OS account per credential
    profile, an OS sandbox, or waiting for M5's VM executor). Creating OS accounts or changing
    security settings for it is the owner's step.~~ (chosen by the owner, 2026-11-24: a separate
    OS account per user, the owner's own tasks included; decisions log, M4b.1: the owner chose the
    execution boundary).
16. For M4b.1's remaining probes (#156). Each is the owner's step; no password ever passes
    through an agent:
    - **Windows:** two local standard accounts, `ada-probe-a` and `ada-probe-b`, created elevated
      once and not in Administrators. For each, a password file the owner writes, DPAPI-encrypted
      under the owner's login
      (`Read-Host -AsSecureString | ConvertFrom-SecureString | Set-Content <file>`).
    - **Linux:** a machine for the probes (the local VM planned for M4d; say which). On it, as
      root: two system users with no password, plus the one sudoers drop-in and the one polkit
      rule the spike supplies. Only for the optional bwrap probe: the bwrap AppArmor profile.
    - **For the live probes only:** both CLIs signed in inside `ada-probe-a` on the owner's plan,
      on Windows and on the Linux machine.
    - **macOS, if a Mac is available:** two hidden standard accounts and one sudoers drop-in.
    - **Answers to the remaining questions:**
      - Is a second user's outbound network unrestricted in M4b?
      - One account per user (or per credential profile), or two with a CLI broker?
      - Where do the CLIs live for the accounts, and does Ada pin their versions?
      - On Linux, a polkit rule or a sudoers drop-in?
      - Is a Mac available?
      - Should the accounts be hidden from the Windows sign-in screen?
    - **Afterwards:** the scratch accounts, their profile folders and the password files are
      removed again.
