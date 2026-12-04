//go:build windows && (amd64 || arm64)

package source

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestAnOnlineOnlyFileIsReadWithItsContent(t *testing.T) {
	dir := cloudRoot(t)
	path := filepath.Join(dir, "config")
	want := "[core]\n\tbare = false\n"
	onlineOnly(t, path, []byte(want))
	if n := cloudFetchCount(path); n != 0 || !isOnlineOnly(path) {
		t.Fatalf("the file was fetched before Ada read it (%d fetches)", n)
	}
	got, info, err := readFile(path, maxFileSize)
	if err != nil {
		t.Fatalf("reading an online-only file: %v", err)
	}
	if string(got) != want {
		t.Fatalf("read %q, want %q", got, want)
	}
	if info.Size() != int64(len(want)) {
		t.Fatalf("size %d, want %d", info.Size(), len(want))
	}
	if n := cloudFetchCount(path); n != 1 {
		t.Fatalf("the provider served the content %d times, want once", n)
	}
}

func TestARepositoryWithAnOnlineOnlyConfigAndIndexInspectsAsItIs(t *testing.T) {
	dir := filepath.Join(cloudRoot(t), "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "README.md"), "hello\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "first")
	git(t, dir, "remote", "add", "origin", "https://example.com/team/repo.git")
	write(t, filepath.Join(dir, "README.md"), "hello, edited\n")
	in := newInspector(t)
	want := inspect(t, in, dir)
	for _, name := range []string{"config", "index"} {
		path := filepath.Join(dir, ".git", name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		onlineOnly(t, path, data)
	}
	got := inspect(t, in, dir)
	if len(want.Identity.Remotes) != 1 || len(want.Status.Unstaged) != 1 {
		t.Fatalf("the inspection before is not the fixture's: %+v", want)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inspection with an online-only config and index:\n%+v\nwant\n%+v", got, want)
	}
	for _, name := range []string{"config", "index"} {
		if cloudFetchCount(filepath.Join(dir, ".git", name)) == 0 {
			t.Fatalf(".git/%s was not read through the provider", name)
		}
	}
}
