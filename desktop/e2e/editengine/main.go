//go:build fakeengine

// A test-only protocol shim for the workspace flow: the existing fake engine does the protocol,
// while this peer, on the start message, writes the agent's changes into the task's working
// directory (the attempt's worktree), so Ada has something to commit, check and show; the
// editor's diff view gets its own set (diffPrompt). It runs
// no model and executes nothing from the task's text; it runs git only to make a submodule.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// edits are the agent's changes: a patch holding HTML, a new file whose name holds a
// right-to-left override, which the UI must mark, and a fake access key the secret scan reports.
var edits = map[string]string{
	"README.md":             "# fixture\n\nEdited by the agent: <b>bold</b> <script>alert(1)</script>\n",
	"notes/rtl\u202etxt.md": "named to look like a .txt file\n",
	"fixtures/key.txt":      "key = \"AKIA" + strings.Repeat("Q", 16) + "\"\n",
}

// diffPrompt starts the prompt of a task whose changes the editor's diff view shows: an edit, a
// rename, a deletion, an addition, a file over the 1 MiB read limit and a binary file, against
// the files the extension's test workspace commits under src/.
const diffPrompt = "complete the diff view"

var diffEdits = map[string]string{
	"src/edit.txt":     "one\ntwo, from the agent\n",
	"src/new-name.txt": renamed + "and one line more\n",
	"src/added.txt":    "added by the agent\n",
	"src/big.txt":      strings.Repeat("a line of a file over the read limit\n", 40000),
	"src/image.bin":    "\x00\x01\x02 binary\n",
}

// renamed is src/old-name.txt as the test workspace commits it.
const renamed = "the first line\nthe second line\nthe third line\nthe fourth line\nthe fifth line\nthe sixth line\n"

var diffRemoved = []string{"src/old-name.txt", "src/remove.txt"}

// refineFinding, as a review finding of a diff view task, gives its refine a change of its own:
// a refine's prompt is the task's prompt and its findings, so without it the refine would write
// the same files again and commit nothing new.
const refineFinding = "add one more line to src/edit.txt"

// namesPrompt starts the prompt of a task whose changes the IDE plugin's test opens for their
// names and types: a format character in a name, an archive and a class file holding text, which
// the IDE would otherwise open from a copy on disk, and a submodule. On Linux it adds a name with
// markup, a name that is not UTF-8 and a symbolic link (namesOnLinux).
const namesPrompt = "complete the names in the IDE"

var namesEdits = map[string]string{
	"notes/rtl\u202etxt.md": "named to look like a .txt file\n",
	"src/lib.jar":           "not an archive\n",
	"src/Main.class":        "not a class file\n",
}

// namesOnLinux writes what Windows or macOS cannot hold: a name with markup, a name that is not
// UTF-8 and a symbolic link.
func namesOnLinux(dir string) {
	write(dir, map[string]string{"<html><i>bold.md": "a name with markup\n", "notes/caf\xe9.md": "latin-1\n"}, nil)
	if err := os.Symlink("rtl\u202etxt.md", filepath.Join(dir, "notes", "link")); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

// submodule commits a repository of its own under dir, which Ada's commit records as a gitlink.
func submodule(dir string) {
	module := filepath.Join(dir, "vendor", "module")
	write(module, map[string]string{"README.md": "a repository inside the task's\n"}, nil)
	env := []string{}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			env = append(env, v)
		}
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "README.md"},
		{"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=", "commit", "-q", "--no-verify", "-m", "first"},
	} {
		git := exec.Command("git", args...)
		git.Dir, git.Env = module, env
		if out, err := git.CombinedOutput(); err != nil {
			fmt.Fprintln(os.Stderr, err, string(out))
		}
	}
}

// write applies one set of edits to the task's working directory, logging what fails.
func write(dir string, set map[string]string, removed []string) {
	for name, content := range set {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
		} else if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	for _, name := range removed {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
}

func run() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	configBytes, err := os.ReadFile(self + ".json")
	if err != nil {
		return err
	}
	var config struct{ Engine string }
	if err := json.Unmarshal(configBytes, &config); err != nil {
		return err
	}
	child := exec.Command(config.Engine, os.Args[1:]...)
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	input, err := child.StdinPipe()
	if err != nil {
		return err
	}
	if err = child.Start(); err != nil {
		return err
	}
	go func() {
		defer input.Close()
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 4096), 4<<20)
		for scanner.Scan() {
			line := scanner.Bytes()
			var start struct {
				Type string `json:"type"`
				Task struct {
					Dir    string `json:"dir"`
					Prompt string `json:"prompt"`
				} `json:"task"`
			}
			if json.Unmarshal(line, &start) == nil && start.Type == "start" && start.Task.Dir != "" {
				if strings.HasPrefix(start.Task.Prompt, namesPrompt) {
					write(start.Task.Dir, namesEdits, nil)
					submodule(start.Task.Dir)
					if runtime.GOOS == "linux" {
						namesOnLinux(start.Task.Dir)
					}
				} else if strings.HasPrefix(start.Task.Prompt, diffPrompt) {
					write(start.Task.Dir, diffEdits, diffRemoved)
					if strings.Contains(start.Task.Prompt, refineFinding) {
						write(start.Task.Dir, map[string]string{"src/edit.txt": diffEdits["src/edit.txt"] + "and one more from a refine\n"}, nil)
					}
				} else {
					write(start.Task.Dir, edits, nil)
				}
			}
			if _, err := input.Write(append(line, '\n')); err != nil {
				return
			}
		}
	}()
	return child.Wait()
}
