package source

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// HeldWorkdir is a check's working directory inside a worktree, held open with
// every directory from the worktree down to it, each opened without following
// a link. It keeps naming the directory that was checked until Close.
type HeldWorkdir struct {
	path  string     // The joined path of the working directory.
	dirs  []*os.File // The worktree root first, the working directory last.
	paths []string   // The path each of dirs was opened at.
}

// HoldWorkdirNoFollow opens rel inside worktree using no-follow directory
// handles, refusing an invalid name and any symlink or reparse point on the
// path, and keeps them open until Close.
func HoldWorkdirNoFollow(worktree, rel string) (*HeldWorkdir, error) {
	if rel == "" {
		rel = "."
	}
	if rel != "." {
		if strings.ContainsAny(rel, "\x00\\:") || strings.HasPrefix(rel, "/") || strings.HasSuffix(rel, "/") {
			return nil, fmt.Errorf("invalid check workdir %q", rel)
		}
		for _, p := range strings.Split(rel, "/") {
			if p == "" || p == "." || p == ".." || strings.EqualFold(p, ".git") {
				return nil, fmt.Errorf("invalid check workdir %q", rel)
			}
		}
	}
	h := &HeldWorkdir{path: worktree, paths: []string{worktree}}
	var parts []string
	if rel != "." {
		parts = strings.Split(rel, "/")
		h.path = filepath.Join(worktree, filepath.FromSlash(rel))
		for i := range parts {
			h.paths = append(h.paths, filepath.Join(worktree, filepath.Join(parts[:i+1]...)))
		}
	}
	dirs, err := holdDirsNoFollow(worktree, parts, rel)
	if err != nil {
		return nil, err
	}
	h.dirs = dirs
	return h, nil
}

// Path is the working directory's path, joined from the worktree and rel.
func (h *HeldWorkdir) Path() string { return h.path }

// Close releases every held directory; a second call does nothing.
func (h *HeldWorkdir) Close() error {
	var first error
	for _, d := range h.dirs {
		if err := d.Close(); err != nil && first == nil {
			first = err
		}
	}
	h.dirs = nil
	return first
}
