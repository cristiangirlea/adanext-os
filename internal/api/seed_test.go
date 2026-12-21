package api

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/cristiangirlea/ada-os/internal/store"
)

// seededStore is a database made once by the real migrations and store calls. Each test opens its
// own copy: running the migrations per test took most of the setup.
type seededStore struct {
	seed     func(context.Context, *store.Store) error
	once     sync.Once
	database []byte
	err      error
}

func (d *seededStore) open(t *testing.T, path string) *store.Store {
	t.Helper()
	dir := t.TempDir() // Outside the Once: a failure here is this test's alone.
	d.once.Do(func() { d.database, d.err = d.build(filepath.Join(dir, "seed.db")) })
	if d.err != nil {
		t.Fatalf("seed the store: %v", d.err)
	}
	if err := os.WriteFile(path, d.database, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func (d *seededStore) build(path string) ([]byte, error) {
	ctx := context.Background()
	s, err := store.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(d.seed(ctx, s), s.Close()); err != nil {
		return nil, err
	}
	// The last close folds the write-ahead log into the file; a log left behind would be lost here.
	if _, err := os.Stat(path + "-wal"); err == nil {
		return nil, errors.New("the closed store still has a write-ahead log")
	}
	return os.ReadFile(path)
}

var (
	repoOnce  sync.Once
	repoFiles fstest.MapFS
	repoErr   error
)

// repoTemplate is newRepo's repository. Git builds it once; each test gets its own copy of the files.
func repoTemplate(t *testing.T) fstest.MapFS {
	t.Helper()
	dir := t.TempDir() // Outside the Once: a failure here is this test's alone.
	repoOnce.Do(func() { repoFiles, repoErr = buildRepo(dir) })
	if repoErr != nil {
		t.Fatalf("build the repository: %v", repoErr)
	}
	return repoFiles
}

func buildRepo(dir string) (fstest.MapFS, error) {
	git := func(args ...string) func() error {
		// No background maintenance: it would still be changing the repository while it is read.
		args = append([]string{"-c", "gc.auto=0", "-c", "maintenance.auto=false"}, args...)
		return func() error { _, err := gitOutput(dir, args...); return err }
	}
	write := func(name, content string) func() error {
		return func() error {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			return os.WriteFile(path, []byte(content), 0o644)
		}
	}
	for _, step := range []func() error{
		git("init", "-q"),
		write("a.txt", "one\n"),
		write(".gitignore", "build/\n"),
		git("add", "-A"),
		git("commit", "-q", "-m", "first"),
		write("a.txt", "one\nstaged\n"),
		git("add", "a.txt"),
		write("a.txt", "one\nstaged\nunstaged\n"),
		write("notes/n.bin", "\x00\x01note\r\n"),
		write(".env", "TOKEN=x\n"),
		write("build/out.bin", "built\n"),
	} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	files := fstest.MapFS{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		file := &fstest.MapFile{Mode: info.Mode()}
		if !d.IsDir() {
			if file.Data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		files[filepath.ToSlash(name)] = file
		return nil
	})
	return files, err
}
