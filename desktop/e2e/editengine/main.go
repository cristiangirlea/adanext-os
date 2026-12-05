//go:build fakeengine

// A test-only protocol shim for the workspace flow: the existing fake engine does the protocol,
// while this peer, on the start message, writes the agent's changes into the task's working
// directory (the attempt's worktree), so Ada has something to commit, check and show; the
// editor's diff view gets its own set (diffPrompt). It runs
// no model and executes nothing from the task's text.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
				if strings.HasPrefix(start.Task.Prompt, diffPrompt) {
					write(start.Task.Dir, diffEdits, diffRemoved)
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
