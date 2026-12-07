//go:build !windows

// Package singleinstance is a no-op outside Windows. ZipScope is a Windows
// desktop app; the stub keeps `go test ./...` working on other platforms.
package singleinstance

// Server is unused on non-Windows platforms.
type Server struct{}

// Acquire always reports this process as the primary instance.
func Acquire(name, target string) (*Server, bool, error) {
	return &Server{}, true, nil
}

// Serve does nothing.
func (s *Server) Serve(onOpen func(string)) {}

// Close does nothing.
func (s *Server) Close() {}
