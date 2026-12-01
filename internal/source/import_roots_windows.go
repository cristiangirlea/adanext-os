package source

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

var importDriveType = windows.GetDriveType

func localImportVolume(volume string) bool {
	name, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return false
	}
	switch importDriveType(name) {
	case windows.DRIVE_UNKNOWN, windows.DRIVE_REMOTE, windows.DRIVE_NO_ROOT_DIR:
		return false
	}
	return true
}

func importDirectoryPath(dir *os.File) (string, error) {
	buf := make([]uint16, 256)
	for {
		n, err := windows.GetFinalPathNameByHandle(windows.Handle(dir.Fd()), &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", err
		}
		if n < uint32(len(buf)) {
			return strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`), nil
		}
		buf = make([]uint16, n+1)
	}
}

func walkImportDirectory(volume string, parts []string, rootDepth int, list bool, anchor *os.File) (*os.File, error) {
	var err error
	var dir *os.File
	full := volume
	for depth := 0; ; depth++ {
		access := uint32(windows.FILE_TRAVERSE | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE)
		if list && depth == len(parts) {
			access |= windows.FILE_LIST_DIRECTORY
		}
		var next windows.Handle
		if depth == 0 {
			next, err = openReparsePoint(volume, access)
		} else {
			name := parts[depth-1]
			next, err = ntCreate(windows.Handle(dir.Fd()), name, access, windows.FILE_ATTRIBUTE_DIRECTORY, windows.FILE_OPEN, windows.FILE_DIRECTORY_FILE)
			full = filepath.Join(full, name)
			dir.Close()
		}
		if err != nil {
			if anchor != nil && depth <= rootDepth {
				return nil, errLink
			}
			return nil, err
		}
		dir = os.NewFile(uintptr(next), full)
		err = plainDirectory(next)
		if err == nil && depth == rootDepth && anchor != nil && !SameDirectory(anchor, dir) {
			err = errLink
		}
		if err != nil {
			dir.Close()
			return nil, err
		}
		if depth == len(parts) {
			return dir, nil
		}
	}
}
