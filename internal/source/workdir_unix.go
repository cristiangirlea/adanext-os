//go:build !windows

package source

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"

	"golang.org/x/sys/unix"
)

// procSelfFD names a descriptor of this process; tests point it elsewhere.
var procSelfFD = "/proc/self/fd/"

// holdDirsNoFollow opens root and each of parts below it relative to its
// parent's descriptor with O_NOFOLLOW, refusing a link, and keeps them all open.
func holdDirsNoFollow(root string, parts []string, rel string) ([]*os.File, error) {
	dir, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: root, Err: linkError(unix.AT_FDCWD, root, err)}
	}
	held := []*os.File{os.NewFile(uintptr(dir), root)}
	for _, part := range parts {
		next, err := unix.Openat(dir, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			cause := linkError(dir, part, err)
			for _, f := range held {
				f.Close()
			}
			return nil, &os.PathError{Op: "open", Path: rel, Err: cause}
		}
		held = append(held, os.NewFile(uintptr(next), part))
		dir = next
	}
	return held, nil
}

// StartDir is the directory to start a process in, called just before it starts.
func (h *HeldWorkdir) StartDir() (string, error) {
	if h.dirs == nil {
		return "", errors.New("check workdir is no longer held")
	}
	leaf := h.dirs[len(h.dirs)-1]
	held, err := leaf.Stat()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "linux" {
		// Go's forkAndExecInChild changes directory before it rearranges or closes
		// descriptors, so the child resolves its own copy of the held descriptor.
		dir := procSelfFD + strconv.Itoa(int(leaf.Fd()))
		info, err := os.Stat(dir)
		if err != nil {
			return "", fmt.Errorf("check workdir: cannot name the held directory through /proc (is /proc mounted?): %w", err)
		}
		if !os.SameFile(info, held) {
			return "", fmt.Errorf("check workdir: %s is not the held directory", dir)
		}
		return dir, nil
	}
	// No start relative to a descriptor here: a swap between this check and the
	// child's chdir is still possible, but not one made before it.
	for i, d := range h.dirs {
		want, err := d.Stat()
		if err != nil {
			return "", err
		}
		got, err := os.Lstat(h.paths[i])
		if err != nil || !os.SameFile(got, want) {
			return "", fmt.Errorf("check workdir %s changed after it was checked", h.paths[i])
		}
	}
	return h.path, nil
}
