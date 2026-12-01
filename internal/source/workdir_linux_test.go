//go:build linux

package source

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// holdForProc holds root/a and points procSelfFD at a fresh directory for the test.
func holdForProc(t *testing.T) (*HeldWorkdir, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	held, err := HoldWorkdirNoFollow(root, "a")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Close() })
	proc := t.TempDir()
	saved := procSelfFD
	procSelfFD = proc + "/"
	t.Cleanup(func() { procSelfFD = saved })
	return held, proc
}

func TestStartDirRefusesADescriptorPathThatNamesAnotherDirectory(t *testing.T) {
	held, proc := holdForProc(t)
	fd := strconv.Itoa(int(held.dirs[len(held.dirs)-1].Fd()))
	if err := os.Symlink(t.TempDir(), filepath.Join(proc, fd)); err != nil {
		t.Fatal(err)
	}
	dir, err := held.StartDir()
	if err == nil || !strings.Contains(err.Error(), "is not the held directory") {
		t.Fatalf("start dir %q, %v; want the mismatch refused", dir, err)
	}
}

func TestStartDirRefusesWhenProcIsNotMounted(t *testing.T) {
	held, _ := holdForProc(t)
	dir, err := held.StartDir()
	if err == nil || !strings.Contains(err.Error(), "is /proc mounted?") {
		t.Fatalf("start dir %q, %v; want a refusal without /proc", dir, err)
	}
}
