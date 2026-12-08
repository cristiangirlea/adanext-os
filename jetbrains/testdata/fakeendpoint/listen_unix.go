//go:build fakeengine && !windows

package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
)

type unixListener struct{ net.Listener }

func listen(address string, _ bool) (listener, error) {
	if err := os.MkdirAll(filepath.Dir(address), 0700); err != nil {
		return nil, err
	}
	// A killed fixture leaves its socket behind when the test reuses the same address.
	if info, err := os.Lstat(address); err == nil && info.Mode()&os.ModeSocket != 0 {
		if err := os.Remove(address); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", address)
	if err != nil {
		return nil, err
	}
	return unixListener{l}, nil
}

func (l unixListener) accept() (io.ReadWriteCloser, error) { return l.Accept() }
func (l unixListener) close() error                        { return l.Close() }
