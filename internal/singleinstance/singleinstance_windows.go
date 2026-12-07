//go:build windows

// Package singleinstance makes a second launch of ZipScope hand its target to
// the instance that is already running.
//
// Windows opens a new process for every Explorer context menu command, "Open
// with" and shortcut click. ZipScope wants one window with tabs instead, so the
// first process owns a named pipe and every later process forwards its path and
// exits.
package singleinstance

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const (
	pipePrefix    = `\\.\pipe\`
	maxMessage    = 32 * 1024
	connectTimout = 2 * time.Second
)

// Server is the listening end of the single-instance pipe. It only exists in
// the process that owns the pipe.
type Server struct {
	handle windows.Handle
}

// Acquire claims the pipe for name. It returns primary=true when this process
// is the first instance, with a Server that Serve must be called on.
//
// When another instance already owns the pipe, Acquire sends target to it and
// returns primary=false. An empty target still contacts the running instance so
// a plain second launch can open a new tab and raise the window.
func Acquire(name, target string) (*Server, bool, error) {
	if name == "" {
		return nil, false, errors.New("singleinstance: empty pipe name")
	}
	pipe := pipePrefix + name

	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		handle, err := createPipe(pipe)
		if err == nil {
			return &Server{handle: handle}, true, nil
		}
		lastErr = err
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return nil, false, fmt.Errorf("singleinstance: create pipe: %w", err)
		}

		if err := forward(pipe, target); err == nil {
			return nil, false, nil
		} else if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
			// The owner may have exited between our create attempt and connect,
			// or another forwarder is being served. Back off and try to claim
			// the pipe ourselves.
			time.Sleep(50 * time.Millisecond)
			continue
		} else {
			return nil, false, fmt.Errorf("singleinstance: forward: %w", err)
		}
	}
	return nil, false, fmt.Errorf("singleinstance: pipe %q is unusable: %w", pipe, lastErr)
}

// Serve reads forwarded targets until the server is closed. onOpen runs on the
// pipe goroutine, so it must not block for long.
func (s *Server) Serve(onOpen func(string)) {
	go s.loop(onOpen)
}

// Close is intentionally a no-op. The serving goroutine blocks in
// ConnectNamedPipe, and closing the handle underneath it can deadlock in the
// kernel. The pipe is released by the OS when this process exits, which is the
// only time ZipScope stops serving.
func (s *Server) Close() {}

func (s *Server) loop(onOpen func(string)) {
	for {
		err := windows.ConnectNamedPipe(s.handle, nil)
		switch {
		case err == nil:
		case errors.Is(err, windows.ERROR_PIPE_CONNECTED):
			// A client connected before ConnectNamedPipe was called.
		case errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED), errors.Is(err, windows.ERROR_NO_DATA):
			// The client connected and closed again before we got here. Windows
			// reports "pipe is being closed" (ERROR_NO_DATA) but the bytes it
			// wrote are still buffered, so read them before reconnecting.
		default:
			// CloseHandle makes ConnectNamedPipe fail; that is the shutdown path.
			return
		}

		msg, ok := readMessage(s.handle)
		_ = windows.DisconnectNamedPipe(s.handle)
		if ok && onOpen != nil {
			onOpen(msg)
		}
	}
}

func createPipe(pipe string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(pipe)
	if err != nil {
		return 0, err
	}
	return windows.CreateNamedPipe(
		name, // \\.\pipe\name
		windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
		1,    // only one connection at a time
		0,    // output buffer (unused for inbound)
		4096, // input buffer
		0,    // default timeout
		nil,  // default security: same user
	)
}

func forward(pipe, target string) error {
	name, err := windows.UTF16PtrFromString(pipe)
	if err != nil {
		return err
	}

	var handle windows.Handle
	deadline := time.Now().Add(connectTimout)
	for {
		handle, err = windows.CreateFile(
			name,
			windows.GENERIC_WRITE,
			0,   // no sharing
			nil, // default security
			windows.OPEN_EXISTING,
			0, // synchronous
			0,
		)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) || time.Now().After(deadline) {
			return err
		}
		// All pipe instances are busy while the owner serves another launch.
		// Wait briefly and try again instead of failing the user's click.
		time.Sleep(20 * time.Millisecond)
	}
	defer windows.CloseHandle(handle)

	msg := []byte(strings.TrimSpace(target) + "\n")
	if len(msg) > maxMessage {
		msg = append(msg[:maxMessage-1], '\n')
	}
	var written uint32
	return windows.WriteFile(handle, msg, &written, nil)
}

func readMessage(handle windows.Handle) (string, bool) {
	buf := make([]byte, 4096)
	var out bytes.Buffer
	sawNewline := false
	for out.Len() < maxMessage {
		var n uint32
		err := windows.ReadFile(handle, buf, &n, nil)
		if n > 0 {
			out.Write(buf[:n])
		}
		if bytes.IndexByte(out.Bytes(), '\n') >= 0 {
			sawNewline = true
			break
		}
		if err != nil {
			// ERROR_BROKEN_PIPE means the client closed; any bytes it wrote
			// before that are already in out.
			break
		}
	}
	msg := out.Bytes()
	if i := bytes.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	return strings.TrimSpace(string(msg)), sawNewline || len(msg) > 0
}
