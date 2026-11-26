//go:build !windows

package source

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBrowseImportRootThroughTraverseOnlyAncestor(t *testing.T) {
	root := tempDir(t)
	ancestor := filepath.Join(root, "ancestor")
	child := filepath.Join(ancestor, "child")
	if err := os.MkdirAll(filepath.Join(child, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ancestor, 0700) })
	if err := os.Chmod(ancestor, 0333); err != nil {
		t.Fatal(err)
	}
	if _, err := CanonicalImportRoot(child); err != nil {
		t.Fatal(err)
	}
	dirs, _, err := BrowseImportRoot(root, "ancestor/child")
	if err != nil || len(dirs) != 1 || dirs[0].Path != "ancestor/child/nested" {
		t.Fatalf("listing through a traverse-only ancestor: %v %v", dirs, err)
	}
}
