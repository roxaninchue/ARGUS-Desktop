package main

import "io"

// termPTY is a running terminal's pseudo-terminal as Argus reads and writes it: the PTY master
// (*os.File) on macOS and Linux, a ConPTY with its two pipes on Windows (term_pty_windows.go).
type termPTY interface {
	io.Reader
	io.Writer
	io.Closer
}
