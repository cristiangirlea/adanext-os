package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestImportRootRefusesNonLocalVolumeBeforeOpen(t *testing.T) {
	root := filepath.Join(tempDir(t), "missing")
	original := importDriveType
	t.Cleanup(func() { importDriveType = original })
	for _, kind := range []uint32{windows.DRIVE_REMOTE, windows.DRIVE_NO_ROOT_DIR} {
		importDriveType = func(volume *uint16) uint32 {
			if got := windows.UTF16PtrToString(volume); got != volumeRoot(root) {
				t.Errorf("volume: %s", got)
			}
			return kind
		}
		assertRootCode(t, func() error { _, err := CanonicalImportRoot(root); return err }(), BlockRemotePath)
		assertRootCode(t, func() error { _, _, err := BrowseImportRoot(root, ""); return err }(), BlockRemotePath)
	}
}

func TestImportRootShortNameUsesDirectoryIdentity(t *testing.T) {
	root := tempDir(t)
	check := func(root string) bool {
		t.Helper()
		child := filepath.Join(root, "Long folder name")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		p, err := windows.UTF16PtrFromString(child)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]uint16, 32768)
		n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
		if err != nil || n >= uint32(len(buf)) {
			t.Skipf("cannot query short names: %v", err)
		}
		alias := filepath.Base(windows.UTF16ToString(buf[:n]))
		if strings.EqualFold(alias, filepath.Base(child)) {
			return false
		}
		if _, _, err := BrowseImportRoot(root, alias); err != nil {
			t.Fatal(err)
		}
		short, err := OpenImportDirectory(root, alias)
		if err != nil {
			t.Fatal(err)
		}
		defer short.Close()
		long, err := OpenImportDirectory(root, strings.ToUpper(filepath.Base(child)))
		if err != nil {
			t.Fatal(err)
		}
		defer long.Close()
		if !SameDirectory(short, long) {
			t.Fatal("alias did not identify the same directory")
		}
		git(t, child, "init", "-q")
		got, err := newInspector(t).InspectInRoot(t.Context(), short.Name(), root)
		if err != nil || len(got.Blockers) != 0 {
			t.Fatalf("inspect through short name: %v %v", got.Blockers, err)
		}
		inspected, err := OpenSourceDirectory(got.Identity.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer inspected.Close()
		if !SameDirectory(short, inspected) {
			t.Fatal("git inspected a different directory")
		}
		return true
	}
	if check(root) {
		return
	}
	if local := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(local) && !strings.EqualFold(filepath.VolumeName(local), filepath.VolumeName(root)) {
		other, err := os.MkdirTemp(filepath.Join(local, "Temp"), "ada-short-name-")
		if err == nil {
			t.Cleanup(func() { os.RemoveAll(other) })
			if check(other) {
				return
			}
		} else {
			t.Logf("alternate temp volume unavailable: %v", err)
		}
	}
	t.Skip("no 8.3 alias on available temporary volumes")
}
