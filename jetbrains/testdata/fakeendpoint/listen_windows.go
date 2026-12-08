//go:build fakeengine && windows

package main

import (
	"errors"
	"io"
	"net"

	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

type pipeListener struct{ net.Listener }

func listen(address string, single bool) (listener, error) {
	if single {
		name, err := windows.UTF16PtrFromString(address)
		if err != nil {
			return nil, err
		}
		handle, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
			windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 4096, 4096, 0, nil)
		if err != nil {
			return nil, err
		}
		return singlePipe{handle}, nil
	}
	l, err := winio.ListenPipe(address, nil)
	if err != nil {
		return nil, err
	}
	return pipeListener{l}, nil
}

func (l pipeListener) accept() (io.ReadWriteCloser, error) { return l.Accept() }
func (l pipeListener) close() error                        { return l.Close() }

// Keep one server handle and disconnect each client before allowing the next one.
type singlePipe struct{ handle windows.Handle }
type pipeConnection struct{ handle windows.Handle }

func (l singlePipe) accept() (io.ReadWriteCloser, error) {
	if err := windows.ConnectNamedPipe(l.handle, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return nil, err
	}
	return pipeConnection{l.handle}, nil
}

func (l singlePipe) close() error { return windows.CloseHandle(l.handle) }

func (c pipeConnection) Read(buffer []byte) (int, error) {
	var read uint32
	err := windows.ReadFile(c.handle, buffer, &read, nil)
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) {
		err = io.EOF
	}
	return int(read), err
}

func (c pipeConnection) Write(buffer []byte) (int, error) {
	var written uint32
	err := windows.WriteFile(c.handle, buffer, &written, nil)
	return int(written), err
}

func (c pipeConnection) Close() error {
	// DisconnectNamedPipe discards unread data. A successful response must reach the client.
	_ = windows.FlushFileBuffers(c.handle)
	return windows.DisconnectNamedPipe(c.handle)
}
