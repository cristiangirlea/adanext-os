//go:build windows

package source

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

const heldDirAccess = windows.FILE_LIST_DIRECTORY | windows.FILE_TRAVERSE | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE

// holdDirsNoFollow opens root and each of parts below it relative to its
// parent's handle, refusing a reparse point, and shares none of them for
// delete: while they are open no directory on the path can be renamed or
// removed, so the joined path keeps naming the directories that were opened.
func holdDirsNoFollow(root string, parts []string, rel string) ([]*os.File, error) {
	name := root
	if len(name) >= 248 && filepath.VolumeName(name) != "" && !strings.HasPrefix(name, `\\`) {
		name = `\\?\` + filepath.Clean(name)
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: root, Err: err}
	}
	dir, err := windows.CreateFile(p, heldDirAccess, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: root, Err: err}
	}
	held := []*os.File{os.NewFile(uintptr(dir), root)}
	fail := func(path string, err error) ([]*os.File, error) {
		for _, f := range held {
			f.Close()
		}
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	if err := plainDirectory(dir); err != nil {
		return fail(root, err)
	}
	for _, part := range parts {
		next, err := ntCreateShared(dir, part, heldDirAccess, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
			windows.FILE_ATTRIBUTE_DIRECTORY, windows.FILE_OPEN, windows.FILE_DIRECTORY_FILE)
		if err != nil {
			return fail(rel, err)
		}
		held = append(held, os.NewFile(uintptr(next), part))
		dir = next
		if err := plainDirectory(dir); err != nil {
			return fail(rel, err)
		}
	}
	return held, nil
}

// StartDir is the directory to start a process in: the joined path, which
// names the held directory because none on it can be renamed while held.
func (h *HeldWorkdir) StartDir() (string, error) {
	if h.dirs == nil {
		return "", errors.New("check workdir is no longer held")
	}
	return h.path, nil
}
