package source

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// linkDir makes link point at target: a junction on Windows, a symlink elsewhere.
func linkDir(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v: %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestHoldWorkdirRefusesAnInvalidName(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"/a", "a/", "a//b", "a/./b", "../a", "a/..", "a/.git", ".GIT", `a\b`, "c:a", "a\x00"} {
		if held, err := HoldWorkdirNoFollow(root, rel); err == nil {
			held.Close()
			t.Errorf("held %q", rel)
		}
	}
}

func TestHoldWorkdirRefusesALinkAnywhereOnThePath(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	linkDir(t, outside, filepath.Join(root, "linked"))
	for _, rel := range []string{"linked", "linked/inner"} {
		if held, err := HoldWorkdirNoFollow(root, rel); err == nil {
			held.Close()
			t.Errorf("held %q through a link", rel)
		}
	}
	// A worktree root that is itself a link is refused too.
	linkedRoot := filepath.Join(t.TempDir(), "root")
	linkDir(t, outside, linkedRoot)
	if held, err := HoldWorkdirNoFollow(linkedRoot, "inner"); err == nil {
		held.Close()
		t.Error("held a directory under a linked root")
	}
}

func TestHoldWorkdirNamesTheWorktreeOrTheJoinedPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"": root, ".": root, "a/b": filepath.Join(root, "a", "b")} {
		held, err := HoldWorkdirNoFollow(root, rel)
		if err != nil {
			t.Fatalf("%q: %v", rel, err)
		}
		dir, err := held.StartDir()
		if err != nil {
			t.Fatalf("%q: %v", rel, err)
		}
		got, err := os.Stat(dir)
		wantInfo, _ := os.Stat(want)
		if err != nil || !os.SameFile(got, wantInfo) || held.Path() != want {
			t.Errorf("%q: start dir %s, path %s; want %s (%v)", rel, dir, held.Path(), want, err)
		}
		if err := held.Close(); err != nil {
			t.Fatal(err)
		}
		if err := held.Close(); err != nil {
			t.Fatalf("a second Close: %v", err)
		}
		if _, err := held.StartDir(); err == nil {
			t.Errorf("%q: a closed hold still gave a start directory", rel)
		}
	}
}

func TestAHeldWorkdirSwappedAwayIsNeverNamedAsTheReplacement(t *testing.T) {
	for _, swap := range []string{"a/b", "a"} {
		t.Run(swap, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			workdir := filepath.Join(root, "a", "b")
			if err := os.MkdirAll(workdir, 0o755); err != nil {
				t.Fatal(err)
			}
			original, _ := os.Stat(workdir)
			held, err := HoldWorkdirNoFollow(root, "a/b")
			if err != nil {
				t.Fatal(err)
			}
			defer held.Close()
			target := filepath.Join(root, filepath.FromSlash(swap))
			renameErr := os.Rename(target, target+"-moved")
			if runtime.GOOS == "windows" {
				// Held without delete sharing: nothing on the path can be renamed.
				if renameErr == nil {
					t.Fatal("renamed a held directory")
				}
				if dir, err := held.StartDir(); err != nil || dir != workdir {
					t.Fatalf("start dir %s, %v", dir, err)
				}
				// Released, the same rename goes through.
				if err := held.Close(); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(target, target+"-moved"); err != nil {
					t.Fatalf("rename after Close: %v", err)
				}
				return
			}
			if renameErr != nil {
				t.Fatal(renameErr)
			}
			if err := os.MkdirAll(workdir, 0o755); err != nil {
				t.Fatal(err)
			}
			dir, err := held.StartDir()
			if runtime.GOOS == "linux" {
				info, statErr := os.Stat(dir)
				if err != nil || statErr != nil || !os.SameFile(info, original) {
					t.Fatalf("start dir %s (%v, %v) is not the held directory", dir, err, statErr)
				}
				return
			}
			if err == nil {
				t.Fatalf("start dir %s after the swap; want a refusal", dir)
			}
		})
	}
}
