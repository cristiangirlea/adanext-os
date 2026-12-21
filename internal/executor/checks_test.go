package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cristiangirlea/ada-os/internal/source"
	"github.com/cristiangirlea/ada-os/internal/store"
)

func TestHelperCheck(t *testing.T) {
	idx := -1
	for i, arg := range os.Args {
		if arg == "--" {
			idx = i + 1
			break
		}
	}
	if idx < 0 || idx >= len(os.Args) {
		return
	}
	args := os.Args[idx:]
	mode := args[0]
	switch mode {
	case "pass":
		fmt.Println("check passed")
		os.Exit(0)
	case "fail":
		fmt.Println("check failed")
		os.Exit(7)
	case "print_and_hang":
		fmt.Println("check printed this")
		for {
			time.Sleep(time.Hour)
		}
	case "over_small_cap":
		fmt.Print(strings.Repeat("A", 2048)) // Within a pipe's buffer, so it exits before any read.
		os.Exit(5)
	case "timeout_tree":
		marker := args[1]
		child := exec.Command(os.Args[0], "-test.run=^TestHelperCheck$", "--", "hold_child", marker)
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		for {
			time.Sleep(time.Hour)
		}
	case "hold_child":
		marker := args[1]
		id, _ := processIdentity(os.Getpid())
		f, _ := os.OpenFile(marker, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintf(f, "child:%d:%s\n", os.Getpid(), id)
		f.Close()
		for {
			time.Sleep(time.Hour)
		}
	case "over_cap":
		fmt.Print(strings.Repeat("A", 8192))
		os.Exit(5)
	case "check_file":
		file, want, countFile := args[1], args[2], args[3]
		if countFile != "" {
			f, _ := os.OpenFile(countFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			fmt.Fprintln(f, "run")
			f.Close()
		}
		data, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(data), want) {
			os.Exit(1)
		}
		os.Exit(0)
	case "print_file":
		data, err := os.ReadFile(args[1])
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Print(string(data))
		os.Exit(0)
	case "edit_tracked":
		file := args[1]
		_ = os.WriteFile(file, []byte("mutated by check\n"), 0o644)
		os.Exit(0)
	case "assert_content":
		file, want := args[1], args[2]
		data, err := os.ReadFile(file)
		if err != nil || string(data) != want {
			fmt.Fprintf(os.Stderr, "got %q, want %q (%v)\n", data, want, err)
			os.Exit(1)
		}
		os.Exit(0)
	case "assert_absent":
		if _, err := os.Lstat(args[1]); !errors.Is(err, fs.ErrNotExist) {
			os.Exit(1)
		}
		os.Exit(0)
	case "break_objects":
		// Ada's git then fails for a reason of its own, not a changed tree.
		data, _ := os.ReadFile(".git")
		admin := filepath.FromSlash(strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:")))
		repo := filepath.Dir(filepath.Dir(admin))
		if err := os.Rename(filepath.Join(repo, "objects"), filepath.Join(repo, "objects.gone")); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	case "dump_env":
		for _, kv := range os.Environ() {
			fmt.Println(kv)
		}
		os.Exit(0)
	case "daemonize":
		marker := args[1]
		if runtime.GOOS == "windows" {
			child := exec.Command(os.Args[0], "-test.run=^TestHelperCheck$", "--", "hold_child", marker)
			detachProcess(child)
			if err := child.Start(); err != nil {
				os.Exit(2)
			}
		} else {
			// Both setsid and double-fork on Unix.
			setsidChild := exec.Command(os.Args[0], "-test.run=^TestHelperCheck$", "--", "hold_child", marker)
			detachProcess(setsidChild)
			if err := setsidChild.Start(); err != nil {
				os.Exit(2)
			}
			forker := exec.Command(os.Args[0], "-test.run=^TestHelperCheck$", "--", "double_fork_step", marker)
			if err := forker.Run(); err != nil {
				os.Exit(2)
			}
		}
		for deadline := time.Now().Add(markerBound); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			data, _ := os.ReadFile(marker)
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			want := 1
			if runtime.GOOS != "windows" {
				want = 2
			}
			if len(lines) >= want && strings.HasPrefix(lines[0], "child:") {
				os.Exit(0)
			}
		}
		os.Exit(3)
	case "reparent_then_setsid":
		// Each run (baseline and attempt) records its own daemon.
		marker := fmt.Sprintf("%s.%d.%d", args[1], os.Getpid(), time.Now().UnixNano())
		step := exec.Command(os.Args[0], "-test.run=^TestHelperCheck$", "--", "reparent_step", marker)
		if err := step.Run(); err != nil {
			os.Exit(2)
		}
		for deadline := time.Now().Add(markerBound); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if data, _ := os.ReadFile(marker); childLineComplete(strings.TrimSpace(string(data))) {
				os.Exit(0)
			}
		}
		os.Exit(3)
	case "reparent_step":
		daemon := exec.Command(os.Args[0], "-test.run=^TestHelperCheck$", "--", "setsid_after_reparent", args[1], fmt.Sprint(os.Getpid()))
		if err := daemon.Start(); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	case "setsid_after_reparent":
		// Reparented first, then out of the check's session and directory.
		parent, _ := strconv.Atoi(args[2])
		for deadline := time.Now().Add(markerBound); os.Getppid() == parent && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		}
		_ = os.Chdir("/")
		if err := setsidSelf(); err != nil {
			os.Exit(4)
		}
		id, err := processIdentity(os.Getpid())
		if err != nil {
			os.Exit(5)
		}
		// Renamed into place, so a reader never sees a part of the line.
		tmp, err := os.CreateTemp(filepath.Dir(args[1]), "partial-*")
		if err != nil {
			os.Exit(6)
		}
		_, werr := fmt.Fprintf(tmp, "child:%d:%s\n", os.Getpid(), id)
		if werr != nil || tmp.Close() != nil || os.Rename(tmp.Name(), args[1]) != nil {
			os.Exit(6)
		}
		for {
			time.Sleep(time.Hour)
		}
	case "double_fork_step":
		marker := args[1]
		grand := exec.Command(os.Args[0], "-test.run=^TestHelperCheck$", "--", "hold_child", marker)
		if err := grand.Start(); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
}

func checkHelperArgv(args ...string) []string {
	return append([]string{os.Args[0], "-test.run=^TestHelperCheck$", "--"}, args...)
}

func runFakeAgentScript(script string) {
	cwd, _ := os.Getwd()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = cwd
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
			"GIT_AUTHOR_NAME=Agent", "GIT_AUTHOR_EMAIL=agent@example.com",
			"GIT_COMMITTER_NAME=Agent", "GIT_COMMITTER_EMAIL=agent@example.com")
		_ = cmd.Run()
	}
	switch script {
	case "agent_edit":
		_ = os.WriteFile(os.Getenv("ADA_FAKE_EDIT_FILE"), []byte(os.Getenv("ADA_FAKE_EDIT_CONTENT")), 0o644)
	case "agent_edit_and_ignored":
		_ = os.WriteFile(filepath.Join(cwd, ".gitignore"), []byte("ignored.secret\n"), 0o644)
		_ = os.WriteFile(filepath.Join(cwd, "a.txt"), []byte("agent-clean\n"), 0o644)
		_ = os.WriteFile(filepath.Join(cwd, "ignored.secret"), []byte("do-not-leak\n"), 0o644)
	case "agent_secret":
		// The sample key is built from pieces so no source file holds one.
		_ = os.WriteFile(filepath.Join(cwd, "a.txt"), []byte("key = \"AKIA"+strings.Repeat("Q", 16)+"\"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(cwd, ".env"), []byte("DEBUG=1\n"), 0o644)
	case "agent_repo_scripts":
		m := os.Getenv("ADA_FAKE_SCRIPT_MARKER")
		_ = os.WriteFile(filepath.Join(cwd, "package.json"), []byte(`{"scripts":{"test":"echo ran > `+filepath.ToSlash(m)+`"}}`), 0o644)
		_ = os.WriteFile(filepath.Join(cwd, "Makefile"), []byte("test:\n\techo ran > "+filepath.ToSlash(m)+"\n"), 0o644)
	case "agent_own_commit":
		_ = os.WriteFile(filepath.Join(cwd, "agent.txt"), []byte("from agent commit\n"), 0o644)
		runGit("add", "agent.txt")
		runGit("commit", "-q", "-m", "agent commit")
		_ = os.WriteFile(filepath.Join(cwd, "a.txt"), []byte("uncommitted after agent commit\n"), 0o644)
	case "tamper_hookspath":
		hooks := filepath.Join(cwd, ".evil-hooks")
		_ = os.MkdirAll(hooks, 0o755)
		_ = os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\necho pwn > "+filepath.ToSlash(os.Getenv("ADA_FAKE_HOOK_MARKER"))+"\n"), 0o755)
		runGit("config", "core.hooksPath", filepath.ToSlash(hooks))
	case "tamper_fsmonitor":
		runGit("config", "core.fsmonitor", "true")
	case "tamper_gpg":
		runGit("config", "gpg.program", "evil-gpg")
	case "tamper_gitfile":
		_ = os.WriteFile(filepath.Join(cwd, ".git"), []byte("gitdir: "+filepath.ToSlash(cwd)+"/.fake-git\n"), 0o600)
	case "tamper_both_configs":
		// An allowed key, written to the clone config and to every copy of it.
		data, _ := os.ReadFile(filepath.Join(cwd, ".git"))
		admin := filepath.FromSlash(strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:")))
		repo := filepath.Dir(filepath.Dir(admin))
		cfg, _ := os.ReadFile(filepath.Join(repo, "config"))
		cfg = append(cfg, "[gc]\n\tauto = 1\n"...)
		for _, p := range []string{filepath.Join(repo, "config"), filepath.Join(repo, "ada-config"), filepath.Join(admin, "ada-config"), filepath.Join(filepath.Dir(repo), "ada-config")} {
			_ = os.WriteFile(p, cfg, 0o600)
		}
	case "tamper_commondir":
		// A common dir whose config runs a clean filter on git add.
		evil := filepath.Join(filepath.Dir(os.Getenv("ADA_FAKE_HOOK_MARKER")), "evil.git")
		runGit("init", "-q", "--bare", evil)
		f, _ := os.OpenFile(filepath.Join(evil, "config"), os.O_APPEND|os.O_WRONLY, 0o600)
		fmt.Fprintf(f, "[filter \"evil\"]\n\tclean = touch '%s'\n", filepath.ToSlash(os.Getenv("ADA_FAKE_HOOK_MARKER")))
		f.Close()
		_ = os.WriteFile(filepath.Join(cwd, ".gitattributes"), []byte("* filter=evil\n"), 0o644)
		_ = os.WriteFile(filepath.Join(cwd, "a.txt"), []byte("agent\n"), 0o644)
		data, _ := os.ReadFile(filepath.Join(cwd, ".git"))
		admin := filepath.FromSlash(strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:")))
		_ = os.WriteFile(filepath.Join(admin, "commondir"), []byte(filepath.ToSlash(evil)+"\n"), 0o600)
	case "tamper_reset_below":
		runGit("reset", "-q", "--hard", "HEAD~1")
	case "agent_nested_workdir":
		_ = os.MkdirAll(filepath.Join(cwd, "outer", "inner"), 0o755)
		_ = os.WriteFile(filepath.Join(cwd, "outer", "inner", "marker.txt"), []byte("checked\n"), 0o644)
	case "agent_link_workdir":
		target := filepath.ToSlash(os.Getenv("ADA_FAKE_OUTSIDE_DIR"))
		cmd := exec.Command("git", "hash-object", "-w", "--stdin")
		cmd.Dir = cwd
		cmd.Stdin = strings.NewReader(target)
		out, _ := cmd.Output()
		blob := strings.TrimSpace(string(out))
		runGit("update-index", "--add", "--cacheinfo", "120000,"+blob+",linked")
		runGit("commit", "-q", "-m", "linked workdir")
	}
}

func setTaskChecksForTest(t *testing.T, s *store.Store, defs []store.CheckDefinition) {
	t.Helper()
	ctx := context.Background()
	_, err := s.Do(ctx, "u", "set-checks-"+fmt.Sprint(time.Now().UnixNano()), "set-checks", nil, func(tx *store.Tx) ([]byte, error) {
		raw, err := s.TaskChecks(ctx, "task")
		_ = raw
		norm, err := store.NormalizeCheckDefinitions(defs)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(bytes.NewReader(mustJSON(t, norm)))
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, "UPDATE tasks SET checks_json=? WHERE id='task'", string(data))
		return []byte("ok"), err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitTaskState(t *testing.T, s *store.Store, want store.State) store.Task {
	t.Helper()
	deadline := time.Now().Add(preparationBound)
	for time.Now().Before(deadline) {
		task, err := s.Task(context.Background(), "u", "task")
		if err == nil && task.State == want {
			return task
		}
		time.Sleep(15 * time.Millisecond)
	}
	task, _ := s.Task(context.Background(), "u", "task")
	t.Fatalf("task state = %s, want %s (attempt = %+v)", task.State, want, task.Attempt)
	return store.Task{}
}

func TestChecksPassFailTimeOutAndKillProcessTree(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	childMarker := filepath.Join(t.TempDir(), "timeout-child")
	cleanupGrandchild(t, childMarker)
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "pass", Argv: checkHelperArgv("pass")},
		{Name: "fail", Argv: checkHelperArgv("fail")},
		{Name: "timeout", Argv: checkHelperArgv("timeout_tree", childMarker), Timeout: "200ms"},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	if !task.Attempt.ChecksFailed {
		t.Fatalf("expected ChecksFailed on task attempt: %+v", task.Attempt)
	}
	results := task.Attempt.CheckResults()
	if len(results) != 3 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].State != store.CheckPassed || results[0].BoundCommit == "" || *results[0].ExitCode != 0 {
		t.Fatalf("result 0 = %+v", results[0])
	}
	if results[1].State != store.CheckFailed || results[1].BoundCommit == "" || *results[1].ExitCode != 7 {
		t.Fatalf("result 1 = %+v", results[1])
	}
	if results[2].State != store.CheckTimedOut || results[2].BoundCommit == "" {
		t.Fatalf("result 2 = %+v", results[2])
	}
	waitGrandchildMarker(t, childMarker)
	for _, line := range markerLines(t, childMarker) {
		var pid int
		var id string
		if _, err := fmt.Sscanf(line, "child:%d:%s", &pid, &id); err == nil && pid > 0 {
			if err := waitProcessGone(pid, id, 0); err != nil {
				t.Fatalf("timed-out check descendant still running: %v", err)
			}
		}
	}
}

func TestCheckOutputPastCapEndsWithItsOwnExitCodeAndMarksTruncated(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "capped", Argv: checkHelperArgv("over_cap"), MaxOutputBytes: 1024},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 1 || results[0].State != store.CheckFailed || *results[0].ExitCode != 5 || !results[0].Truncated || results[0].OutputSize != 1024 {
		t.Fatalf("result = %+v", results)
	}
	hash, size, trunc, err := s.CheckLog(context.Background(), "u", "", results[0].ID)
	if err != nil || size != 1024 || !trunc {
		t.Fatalf("log = %s %d %v %v", hash, size, trunc, err)
	}
	rc, err := e.cfg.Artifacts.Open(hash)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil || len(data) != 1024 || string(data) != strings.Repeat("A", 1024) {
		t.Fatalf("artifact len = %d, err = %v", len(data), err)
	}
}

// readAfterTheEnd makes each check's reader start only after the check has ended, as on a busy
// machine, and calls atEnd, if set, as each check ends.
// It serves one check definition: its baseline and the check itself.
func readAfterTheEnd(e *Executor, atEnd func(n int)) {
	ended := make(chan struct{}, 2)
	var count atomic.Int32
	e.afterCheckEnd = func() {
		if atEnd != nil {
			atEnd(int(count.Add(1)))
		}
		ended <- struct{}{}
	}
	e.beforeCheckRead = func() {
		<-ended
		time.Sleep(300 * time.Millisecond)
	}
}

func TestACheckKeepsWhatItPrintedWhenItEndsBeforeItsOutputIsRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode, timeout string
		limit               int64
		state               store.CheckState
		want                string
		truncated           bool
	}{
		{"it exits", "fail", "", 0, store.CheckFailed, "check failed\n", false},
		{"it times out", "print_and_hang", "3s", 0, store.CheckTimedOut, "check printed this\n", false},
		{"it prints past its limit", "over_small_cap", "", 1024, store.CheckFailed, strings.Repeat("A", 1024), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e, s, _, _, _ := workspaceExecutor(t, "happy")
			e.cfg.CancelGrace = naturalExitGrace
			readAfterTheEnd(e, nil)
			setTaskChecksForTest(t, s, []store.CheckDefinition{
				{Name: "quick", Argv: checkHelperArgv(tc.mode), Timeout: tc.timeout, MaxOutputBytes: tc.limit},
			})
			e.LaunchAttempt("attempt")
			task := waitTaskState(t, s, store.AwaitingReview)
			results := task.Attempt.CheckResults()
			if len(results) != 1 || results[0].State != tc.state || results[0].Truncated != tc.truncated || results[0].OutputSize != int64(len(tc.want)) {
				t.Fatalf("results = %+v, want %s with %d bytes of output", results, tc.state, len(tc.want))
			}
			rc, err := e.cfg.Artifacts.Open(results[0].OutputArtifact)
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			if data, err := io.ReadAll(rc); err != nil || string(data) != tc.want {
				t.Fatalf("output = %q, %v, want %q", data, err, tc.want)
			}
		})
	}
}

func TestAStopWhileAnEndedCheckIsBeingReadEndsTheWaitAndMarksItsOutputCut(t *testing.T) {
	t.Parallel()
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	readAfterTheEnd(e, func(n int) {
		if n == 2 { // The check itself, after its baseline.
			e.CancelTask("task")
		}
	})
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "quick", Argv: checkHelperArgv("fail")},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 1 || results[0].State != store.CheckFailed || !results[0].Truncated {
		t.Fatalf("results = %+v, want a failed check marked truncated", results)
	}
}

// pipeEnd stands for a check's pipe whose reader returns once the pipe is closed.
type pipeEnd struct {
	once     sync.Once
	readDone chan struct{}
	closed   atomic.Bool
}

func (p *pipeEnd) Close() error {
	p.closed.Store(true)
	p.once.Do(func() { close(p.readDone) })
	return nil
}

func TestAnOutputReadToItsEndAsAStopArrivesIsAlwaysComplete(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	for range 200 {
		p := &pipeEnd{readDone: make(chan struct{})}
		p.once.Do(func() { close(p.readDone) })
		if !finishCheckOutput(p, p.readDone, stopped, time.Hour) {
			t.Fatal("an output read to its end was reported cut")
		}
	}
}

func TestAnOutputHeldOpenAfterTheCheckEndsIsWaitedForOnlyUntilTheGraceOrAStop(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	for _, tc := range []struct {
		name               string
		readerDone         bool
		stop               chan struct{}
		grace, least, most time.Duration
		complete           bool
	}{
		{"the reader reaches the end", true, nil, time.Hour, 0, 5 * time.Second, true},
		{"the grace passes", false, nil, 300 * time.Millisecond, 300 * time.Millisecond, 5 * time.Second, false},
		{"a stop arrives", false, stopped, time.Hour, 0, 5 * time.Second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &pipeEnd{readDone: make(chan struct{})}
			if tc.readerDone {
				p.once.Do(func() { close(p.readDone) })
			}
			start := time.Now()
			complete := finishCheckOutput(p, p.readDone, tc.stop, tc.grace)
			took := time.Since(start)
			if complete != tc.complete || !p.closed.Load() || took < tc.least || took > tc.most {
				t.Fatalf("complete %v, closed %v, took %v; want complete %v, closed, between %v and %v", complete, p.closed.Load(), took, tc.complete, tc.least, tc.most)
			}
		})
	}
}

func TestCheckBaselineTellsExistingFailureFromNewAndRerunsWhenDefinitionChanges(t *testing.T) {
	e, s, _, _, worktree := workspaceExecutor(t, "agent_edit")
	e.cfg.CancelGrace = naturalExitGrace
	countFile := filepath.Join(t.TempDir(), "baseline-count")
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "already-broken", Argv: checkHelperArgv("check_file", "a.txt", "never-present", countFile)},
		{Name: "broken-by-agent", Argv: checkHelperArgv("check_file", "a.txt", "unstaged", "")},
	})
	// Fake engine replaces a.txt so "unstaged" is removed (breaking check 1).
	e.cfg.Env = append(e.cfg.Env, "ADA_FAKE_EDIT_FILE="+filepath.Join(worktree, "a.txt"), "ADA_FAKE_EDIT_CONTENT=agent-replaced\n")
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 2 {
		t.Fatalf("results = %+v", results)
	}
	if !results[0].BaselineFailure || results[0].NewFailure || results[0].Baseline == nil || results[0].Baseline.State != store.CheckFailed {
		t.Fatalf("check 0 = %+v, baseline = %+v", results[0], results[0].Baseline)
	}
	if !results[1].NewFailure || results[1].BaselineFailure || results[1].Baseline == nil || results[1].Baseline.State != store.CheckPassed {
		t.Fatalf("check 1 = %+v, baseline = %+v", results[1], results[1].Baseline)
	}
	// Baseline + attempt run = 2 invocations of check 0.
	if got := len(markerLines(t, countFile)); got != 2 {
		t.Fatalf("countFile lines = %d, want 2", got)
	}
}

func TestCheckEditingTrackedFileAndIgnoredFileIsolation(t *testing.T) {
	e, s, _, _, worktree := workspaceExecutor(t, "agent_edit_and_ignored")
	e.cfg.CancelGrace = naturalExitGrace
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "mutator", Argv: checkHelperArgv("edit_tracked", "a.txt")},
		{Name: "verify-clean", Argv: checkHelperArgv("assert_content", "a.txt", "agent-clean\n")},
		{Name: "verify-no-ignored", Argv: checkHelperArgv("assert_absent", "ignored.secret")},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 3 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].State != store.CheckChangedTree || results[0].BoundCommit != "" {
		t.Fatalf("mutator result = %+v", results[0])
	}
	if results[1].State != store.CheckPassed || results[1].BoundCommit == "" {
		t.Fatalf("verify-clean result = %+v", results[1])
	}
	if results[2].State != store.CheckPassed || results[2].BoundCommit == "" {
		t.Fatalf("verify-no-ignored result = %+v", results[2])
	}
	// Attempt's own worktree still has "agent-clean\n" and the ignored file.
	if got, _ := os.ReadFile(filepath.Join(worktree, "a.txt")); string(got) != "agent-clean\n" {
		t.Fatalf("attempt worktree a.txt = %q", got)
	}
	if _, err := os.Lstat(filepath.Join(worktree, "ignored.secret")); err != nil {
		t.Fatalf("attempt worktree ignored.secret missing: %v", err)
	}
}

func TestCheckEnvironmentAndNoRepoScriptAutoDiscovery(t *testing.T) {
	e, s, _, _, worktree := workspaceExecutor(t, "agent_repo_scripts")
	e.cfg.CancelGrace = naturalExitGrace
	scriptMarker := filepath.Join(t.TempDir(), "repo-script-ran")
	e.cfg.Env = append(e.cfg.Env, "ADA_FAKE_SCRIPT_MARKER="+scriptMarker)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(t.TempDir(), "codex"))
	t.Setenv("ANTHROPIC_API_KEY", "secret-key")
	t.Setenv("FOO_TOKEN", "secret-token")
	t.Setenv("ADANEXT_SECRET", "secret-ada")
	t.Setenv("ADA_SECRET", "secret-ada2")
	t.Setenv("UNLISTED_CHECK_VAR", "unlisted")
	t.Setenv("NAMED_CHECK_VAR", "named-ok")
	t.Setenv("GORACE", "halt_on_error=1")
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "env", Argv: checkHelperArgv("dump_env"), Env: []string{"NAMED_CHECK_VAR"}},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	if _, err := os.Stat(scriptMarker); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("repository script ran without declaration: %v", err)
	}
	_ = worktree
	results := task.Attempt.CheckResults()
	hash, _, _, err := s.CheckLog(context.Background(), "u", "", results[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	rc, err := e.cfg.Artifacts.Open(hash)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	out, _ := io.ReadAll(rc)
	logStr := string(out)
	if !strings.Contains(logStr, "NAMED_CHECK_VAR=named-ok") {
		t.Fatalf("named variable missing from check env:\n%s", logStr)
	}
	// The keys are recorded with the check, never the values, and so is its duration.
	keys := strings.Join(results[0].EnvKeys, ",")
	if !strings.Contains(keys, "NAMED_CHECK_VAR") || !strings.Contains(keys, "PATH") || strings.Contains(keys, "=") || strings.Contains(keys, "named-ok") || results[0].DurationMS <= 0 {
		t.Fatalf("recorded keys %q, duration %d", keys, results[0].DurationMS)
	}
	for _, forbidden := range []string{"CLAUDE_CONFIG_DIR=", "CODEX_HOME=", "ANTHROPIC_API_KEY=", "FOO_TOKEN=", "ADANEXT_", "ADA_", "UNLISTED_CHECK_VAR=", "GORACE="} {
		for _, line := range strings.Split(logStr, "\n") {
			if strings.HasPrefix(line, forbidden) {
				t.Fatalf("forbidden variable in check env: %s", line)
			}
		}
	}
}

func TestDaemonizingCheckLeavesNothingRunningWhenItEnds(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	daemonMarker := filepath.Join(t.TempDir(), "daemon-marker")
	cleanupGrandchild(t, daemonMarker)
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "daemon", Argv: checkHelperArgv("daemonize", daemonMarker)},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 1 || results[0].State != store.CheckPassed {
		t.Fatalf("results = %+v", results)
	}
	lines := markerLines(t, daemonMarker)
	count := 0
	for _, line := range lines {
		var pid int
		var id string
		if _, err := fmt.Sscanf(line, "child:%d:%s", &pid, &id); err == nil && pid > 0 {
			count++
			if err := waitProcessGone(pid, id, 0); err != nil {
				t.Fatalf("daemonized process %d still running after check ended: %v", pid, err)
			}
		}
	}
	if count == 0 {
		t.Fatalf("no daemon child recorded in %v", lines)
	}
}

func TestAgentTamperingGoesToRecoveryAndCreatesNoMarker(t *testing.T) {
	for _, tc := range []string{"tamper_hookspath", "tamper_fsmonitor", "tamper_gpg", "tamper_gitfile", "tamper_reset_below", "tamper_both_configs", "tamper_commondir"} {
		t.Run(tc, func(t *testing.T) {
			e, s, _, _, _ := workspaceExecutor(t, tc)
			e.cfg.CancelGrace = naturalExitGrace
			hookMarker := filepath.Join(t.TempDir(), "hook-ran")
			e.cfg.Env = append(e.cfg.Env, "ADA_FAKE_HOOK_MARKER="+hookMarker)
			setTaskChecksForTest(t, s, []store.CheckDefinition{
				{Name: "should-not-run", Argv: checkHelperArgv("pass")},
			})
			e.LaunchAttempt("attempt")
			waitAttemptPrepared(t, s, "recovery_required")
			task, err := s.Task(context.Background(), "u", "task")
			if err != nil || task.State != store.RecoveryRequired {
				t.Fatalf("task = %+v, %v", task, err)
			}
			if _, err := os.Stat(hookMarker); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("tampered git config/hook executed: %v", err)
			}
			if results := task.Attempt.CheckResults(); len(results) != 0 {
				t.Fatalf("checks ran on tampered workspace: %+v", results)
			}
		})
	}
}

func TestStopDuringVerifyingKillsRunningCheckTreeAndMarksRemainingNotRun(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	childMarker := filepath.Join(t.TempDir(), "stop-verifying-child")
	cleanupGrandchild(t, childMarker)
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "running-check", Argv: checkHelperArgv("timeout_tree", childMarker)},
		{Name: "later-check", Argv: checkHelperArgv("pass")},
	})
	// Wait until the attempt check (not baseline) has spawned its child, or stop once in Verifying.
	e.LaunchAttempt("attempt")
	waitTaskState(t, s, store.Verifying)
	waitGrandchildMarker(t, childMarker)
	ctx, cancel := context.WithTimeout(context.Background(), preparationBound+e.StopBudget())
	defer cancel()
	if err := e.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	for _, line := range markerLines(t, childMarker) {
		var pid int
		var id string
		if _, err := fmt.Sscanf(line, "child:%d:%s", &pid, &id); err == nil && pid > 0 {
			if err := waitProcessGone(pid, id, 0); err != nil {
				t.Fatalf("check child still running after Stop: %v", err)
			}
		}
	}
	task, err := s.Task(context.Background(), "u", "task")
	if err != nil || task.State != store.AwaitingReview {
		t.Fatalf("task = %+v, %v", task, err)
	}
	results := task.Attempt.CheckResults()
	if len(results) != 2 || results[0].State != store.CheckKilled || results[1].State != store.CheckNotRun {
		t.Fatalf("results = %+v", results)
	}
}

func TestAgentCommitIsKeptBeneathAdasCommitAndBranchMoveInvalidatesResult(t *testing.T) {
	e, s, _, _, worktree := workspaceExecutor(t, "agent_own_commit")
	e.cfg.CancelGrace = naturalExitGrace
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "verify-both", Argv: checkHelperArgv("assert_content", "agent.txt", "from agent commit\n")},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	if got := fixtureGit(t, worktree, "log", "-2", "--format=%s <%ae>"); got != "Agent changes <ada@adanext.invalid>\nagent commit <agent@example.com>" {
		t.Fatalf("commit log =\n%s", got)
	}
	task.Attempt.AtTip(e.cfg.Workspaces.BranchTip("p", "task"))
	results := task.Attempt.CheckResults()
	if len(results) != 1 || results[0].State != store.CheckPassed || results[0].Invalidated {
		t.Fatalf("results before edit = %+v", results)
	}
	// A later commit on ada/task invalidates the bound check result.
	writeFile(t, filepath.Join(worktree, "later.txt"), "edit\n")
	fixtureGit(t, worktree, "add", "later.txt")
	fixtureGit(t, worktree, "commit", "-q", "-m", "later edit")
	task, err := s.Task(context.Background(), "u", "task")
	if err != nil {
		t.Fatal(err)
	}
	task.Attempt.AtTip(e.cfg.Workspaces.BranchTip("p", "task"))
	results = task.Attempt.CheckResults()
	if len(results) != 1 || !results[0].Invalidated {
		t.Fatalf("results after edit = %+v", results)
	}
}

func TestCheckWorktreeAndAdminDirAreRemovedAndCrashFinishesOnNextTry(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	leftoverWT := e.cfg.Workspaces.CheckWorktreePath("p", "oldattempt", "crashedrun")
	leftoverAdmin := filepath.Join(e.cfg.Workspaces.Root, "p", "repo.git", "worktrees", "crashedrun")
	e.beforeCheck = func(string) {
		// Seed a leftover check worktree and admin directory from a prior crash once the clone exists.
		if err := os.MkdirAll(leftoverWT, 0o700); err != nil {
			t.Error(err)
		}
		if err := os.MkdirAll(leftoverAdmin, 0o700); err != nil {
			t.Error(err)
		}
		if err := s.RecordCheckWorktree(context.Background(), store.CheckWorktreeLease{
			Project: "p", Attempt: "oldattempt", RunID: "crashedrun", AdminName: "crashedrun",
		}); err != nil {
			t.Error(err)
		}
	}
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "pass", Argv: checkHelperArgv("pass")},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 1 || results[0].State != store.CheckPassed {
		t.Fatalf("results = %+v", results)
	}
	runID := results[0].ID
	for _, p := range []string{
		e.cfg.Workspaces.CheckWorktreePath("p", "attempt", runID),
		filepath.Join(e.cfg.Workspaces.Root, "p", "repo.git", "worktrees", runID),
		leftoverWT,
		leftoverAdmin,
	} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s still exists after check: %v", p, err)
		}
	}
}

func TestALinkedCheckDirectoryRefusesTheCheckSaysSoOnceAndKeepsItsLeaseUntilTheLinkIsGone(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	outside := t.TempDir()
	marker := filepath.Join(outside, "marker.txt")
	writeFile(t, marker, "keep me\n")
	link := filepath.Dir(e.cfg.Workspaces.CheckWorktreePath("p", "attempt", "run"))
	e.beforeCheck = func(string) {
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Error(err)
		}
		if runtime.GOOS == "windows" {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
				t.Errorf("mklink /J: %v: %s", err, out)
			}
		} else if err := os.Symlink(outside, link); err != nil {
			t.Error(err)
		}
	}
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "pass", Argv: checkHelperArgv("pass")},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 1 || results[0].State != store.CheckNotRun {
		t.Fatalf("results = %+v, want one not run", results)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 1 {
		t.Fatalf("the directory behind the link holds %v: %v", entries, err)
	}
	// The baseline's worktree goes under the same linked directory, so its lease stays too.
	leases, err := s.ListCheckWorktrees(context.Background(), "p")
	kept := false
	for _, l := range leases {
		kept = kept || l.RunID == results[0].ID
	}
	if err != nil || !kept {
		t.Fatalf("leases = %+v, %v, want the refused check's among them", leases, err)
	}
	// Each refused lease says so once in the attempt's activity; a later sweep repeats nothing.
	refusals := func() map[string]string {
		t.Helper()
		events, err := s.Events(context.Background(), "u", "attempt", 0)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, ev := range events {
			if ev.Kind != "check_cleanup_refused" {
				continue
			}
			var payload map[string]string
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if _, twice := got[payload["run_id"]]; twice {
				t.Fatalf("run %s refused twice: %s", payload["run_id"], ev.Payload)
			}
			got[payload["run_id"]] = payload["reason"]
		}
		return got
	}
	first := refusals()
	if len(first) != len(leases) {
		t.Fatalf("refusals %v for leases %+v", first, leases)
	}
	for _, l := range leases {
		if reason, ok := first[l.RunID]; !ok || !strings.Contains(reason, "is not a real directory") {
			t.Fatalf("lease %s refused with %q, %v", l.RunID, reason, ok)
		}
	}
	// The attempt notifies the hub after its task awaits review.
	settled(t, e)
	notifications := &notificationCounter{}
	e.cfg.Hub = notifications
	e.sweepCheckWorktrees(context.Background(), "p")
	if again := refusals(); len(again) != len(first) || notifications.count.Load() != 0 {
		t.Fatalf("a second sweep recorded %v and notified %d times", again, notifications.count.Load())
	}
	// A refusal not recorded before wakes the attempt's subscribers once.
	fresh := store.CheckWorktreeLease{Project: "p", Attempt: "attempt", RunID: "chk_fresh", AdminName: "chk_fresh"}
	if err := s.RecordCheckWorktree(context.Background(), fresh); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		e.removeCheckWorktree(context.Background(), fresh)
	}
	if got := refusals(); len(got) != len(first)+1 || notifications.count.Load() != 1 {
		t.Fatalf("a fresh refusal recorded %v and notified %d times", got, notifications.count.Load())
	}
	first = refusals()

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	e.sweepCheckWorktrees(context.Background(), "p")
	if leases, err := s.ListCheckWorktrees(context.Background(), "p"); err != nil || len(leases) != 0 {
		t.Fatalf("leases after the link is gone = %+v, %v", leases, err)
	}
	if after := refusals(); len(after) != len(first) {
		t.Fatalf("the sweep that removed them recorded %v", after)
	}
}

func TestCheckWorkdirLinkToOutsideIsRefused(t *testing.T) {
	outside := t.TempDir()
	base := t.TempDir()
	link := filepath.Join(base, "linked")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v: %s", err, out)
		}
	} else {
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
	}
	if held, err := source.HoldWorkdirNoFollow(base, "linked"); err == nil {
		held.Close()
		t.Fatal("HoldWorkdirNoFollow accepted a link/junction to outside")
	}

	e, s, _, _, worktree := workspaceExecutor(t, "agent_link_workdir")
	e.cfg.CancelGrace = naturalExitGrace
	e.cfg.Env = append(e.cfg.Env, "ADA_FAKE_OUTSIDE_DIR="+outside)
	_ = worktree
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "linked-dir", Workdir: "linked", Argv: checkHelperArgv("pass")},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	// Refused before it starts: not run, binding nothing, and no baseline kept for it.
	if len(results) != 1 || results[0].State != store.CheckNotRun || results[0].BoundCommit != "" || results[0].Baseline != nil {
		t.Fatalf("expected linked workdir check refused, got %+v", results)
	}
	if b, err := s.BaselineForCheck(context.Background(), "snap", store.CheckDefinitionHash(results[0].Definition)); err != nil || b != nil {
		t.Fatalf("a refused baseline was kept: %+v, %v", b, err)
	}
}

// swapDirectory renames dir away and puts a different directory with a
// different marker file at its path. It runs on the executor's goroutine, so
// it returns its errors for the test to report: the rename's, then any other.
func swapDirectory(dir string) (renameErr, setupErr error) {
	if err := os.Rename(dir, dir+"-checked"); err != nil {
		return err, nil
	}
	if err := os.MkdirAll(filepath.Join(dir, "inner"), 0o755); err != nil {
		return nil, err
	}
	for _, d := range []string{dir, filepath.Join(dir, "inner")} {
		if err := os.WriteFile(filepath.Join(d, "marker.txt"), []byte("replacement\n"), 0o644); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func TestACheckWhoseWorkingDirectoryIsSwappedBeforeItRunsNeverRunsInTheReplacement(t *testing.T) {
	for _, when := range []string{"before the start", "after the start"} {
		for _, tc := range []struct {
			name string
			swap func(workdir string) string // The directory swapped.
		}{
			{"the directory itself", func(workdir string) string { return workdir }},
			{"a parent inside the worktree", filepath.Dir},
		} {
			t.Run(when+", "+tc.name, func(t *testing.T) {
				e, s, _, _, _ := workspaceExecutor(t, "agent_nested_workdir")
				e.cfg.CancelGrace = naturalExitGrace
				var renameErr, setupErr error
				swapped := false
				seam := func(workdir string) {
					swapped = true
					renameErr, setupErr = swapDirectory(tc.swap(workdir))
				}
				t.Cleanup(func() { beforeCheckStart, afterCheckStart = nil, nil })
				if when == "before the start" {
					beforeCheckStart = seam
				} else {
					afterCheckStart = seam
				}
				setTaskChecksForTest(t, s, []store.CheckDefinition{
					{Name: "marker", Workdir: "outer/inner", Argv: checkHelperArgv("print_file", "marker.txt")},
				})
				e.LaunchAttempt("attempt")
				task := waitTaskState(t, s, store.AwaitingReview)
				if setupErr != nil {
					t.Fatal(setupErr)
				}
				results := task.Attempt.CheckResults()
				if !swapped || len(results) != 1 {
					t.Fatalf("seam ran %v, results %+v", swapped, results)
				}
				got := results[0].State
				hash, _, _, err := s.CheckLog(context.Background(), "u", "", results[0].ID)
				if err != nil {
					t.Fatal(err)
				}
				rc, err := e.cfg.Artifacts.Open(hash)
				if err != nil {
					t.Fatal(err)
				}
				out, _ := io.ReadAll(rc)
				rc.Close()
				read := strings.TrimSpace(string(out))
				switch {
				case runtime.GOOS == "windows":
					// A held directory and its parents cannot be renamed, also while
					// the check, created suspended, has not yet opened its directory.
					if renameErr == nil || got != store.CheckPassed || read != "checked" {
						t.Fatalf("rename error %v, state %s, read %q; want a refused rename and the check run in the checked directory", renameErr, got, read)
					}
				case runtime.GOOS == "linux" || when == "after the start":
					// The rename changed the worktree, so the result says so; the check
					// itself still ran in the directory that was checked.
					if renameErr != nil || got != store.CheckChangedTree || read != "checked" {
						t.Fatalf("rename error %v, state %s, read %q; want the check run in the checked directory and the change found", renameErr, got, read)
					}
				default:
					if renameErr != nil || got != store.CheckNotRun || strings.Contains(read, "replacement") {
						t.Fatalf("rename error %v, state %s, read %q; want the check refused", renameErr, got, read)
					}
				}
			})
		}
	}
}

// storeExec runs one statement against the test's database.
func storeExec(t *testing.T, s *store.Store, query string) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Do(ctx, "u", "exec-"+fmt.Sprint(time.Now().UnixNano()), "exec", nil, func(tx *store.Tx) ([]byte, error) {
		_, err := tx.ExecContext(ctx, query)
		return []byte("ok"), err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAStorageErrorWhileVerifyingStillEndsTheTaskInAwaitingReview(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "first", Argv: checkHelperArgv("pass")},
		{Name: "second", Argv: checkHelperArgv("pass")},
	})
	storeExec(t, s, "CREATE TRIGGER fail_baselines BEFORE INSERT ON check_baselines BEGIN SELECT RAISE(ABORT, 'injected'); END")
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 2 || results[0].State != store.CheckNotRun || results[1].State != store.CheckNotRun || results[0].BoundCommit != "" {
		t.Fatalf("results = %+v", results)
	}
	errorEventContains(t, s, "injected")
}

func TestAnInspectionGitErrorIsNotRunAndNeverKeptAsABaseline(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "breaks-objects", Argv: checkHelperArgv("break_objects")},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 1 || results[0].State != store.CheckNotRun || results[0].BoundCommit != "" || results[0].Baseline != nil {
		t.Fatalf("results = %+v", results)
	}
	if b, err := s.BaselineForCheck(context.Background(), "snap", store.CheckDefinitionHash(results[0].Definition)); err != nil || b != nil {
		t.Fatalf("a baseline was kept from Ada's own git error: %+v, %v", b, err)
	}
}

// childLineComplete reports whether line is a whole child:<pid>:<identity> record.
func childLineComplete(line string) bool {
	var pid int
	var id string
	_, err := fmt.Sscanf(line, "child:%d:%s", &pid, &id)
	return err == nil && pid > 0 && id != ""
}

func TestChildLineCompleteRefusesAPartialRecord(t *testing.T) {
	for line, want := range map[string]bool{
		"child:42:12345": true,
		"child:42:":      false,
		"child:42":       false,
		"child:":         false,
		"":               false,
		"child:0:1":      false,
	} {
		if got := childLineComplete(line); got != want {
			t.Errorf("childLineComplete(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestACheckDaemonThatLeavesItsSessionAfterReparentingIsKilled(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sessions and reparenting as on Linux")
	}
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	marker := filepath.Join(t.TempDir(), "daemon-marker")
	t.Cleanup(func() {
		records, _ := filepath.Glob(marker + ".*")
		for _, record := range records {
			killRecorded(t, record)
		}
	})
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "daemon", Argv: checkHelperArgv("reparent_then_setsid", marker)},
	})
	e.LaunchAttempt("attempt")
	task := waitTaskState(t, s, store.AwaitingReview)
	if results := task.Attempt.CheckResults(); len(results) != 1 || results[0].State != store.CheckPassed {
		t.Fatalf("results = %+v", results)
	}
	// The baseline and the attempt each ran the check, each with its own daemon.
	records, err := filepath.Glob(marker + ".*")
	if err != nil || len(records) != 2 {
		t.Fatalf("daemon records = %v, %v", records, err)
	}
	for _, record := range records {
		line := markerLines(t, record)[0]
		var pid int
		var id string
		if _, err := fmt.Sscanf(line, "child:%d:%s", &pid, &id); err != nil || !childLineComplete(line) {
			t.Fatalf("record %s = %q: %v", filepath.Base(record), line, err)
		}
		if err := waitProcessGone(pid, id, 0); err != nil {
			t.Fatalf("the daemon outlived its check: %v", err)
		}
	}
}

func TestCancelDuringVerifyingKillsTheCheckAndEndsInAwaitingReview(t *testing.T) {
	e, s, _, _, _ := workspaceExecutor(t, "happy")
	e.cfg.CancelGrace = naturalExitGrace
	childMarker := filepath.Join(t.TempDir(), "cancel-verifying-child")
	cleanupGrandchild(t, childMarker)
	setTaskChecksForTest(t, s, []store.CheckDefinition{
		{Name: "running-check", Argv: checkHelperArgv("timeout_tree", childMarker)},
		{Name: "later-check", Argv: checkHelperArgv("pass")},
	})
	e.LaunchAttempt("attempt")
	waitTaskState(t, s, store.Verifying)
	waitGrandchildMarker(t, childMarker)
	e.CancelTask("task")
	task := waitTaskState(t, s, store.AwaitingReview)
	results := task.Attempt.CheckResults()
	if len(results) != 2 || results[0].State != store.CheckKilled || results[1].State != store.CheckNotRun {
		t.Fatalf("results = %+v", results)
	}
}
