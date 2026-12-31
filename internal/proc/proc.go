// Package proc holds helpers for spawning child processes from the TUI.
//
// The TUI owns the console it draws on. A child process that inherits the
// parent's console streams (or, on Windows, opens its own console window)
// can write over the rendered frame or flash a window. Hide detaches the
// child from the console so it cannot corrupt the TUI.
package proc

import (
	"io"
	"os"
	"os/exec"
)

// detachStreams replaces streams bound to the parent's console (os.Stdin,
// and os.Stdout/os.Stderr on either output slot) with nil, which os/exec maps to the null device.
// Pipes, buffers, and other writers/readers are left untouched.
func detachStreams(cmd *exec.Cmd) {
	if cmd.Stdin == os.Stdin {
		cmd.Stdin = nil
	}
	if isConsoleWriter(cmd.Stdout) {
		cmd.Stdout = nil
	}
	if isConsoleWriter(cmd.Stderr) {
		cmd.Stderr = nil
	}
}

func isConsoleWriter(w io.Writer) bool {
	return w == io.Writer(os.Stdout) || w == io.Writer(os.Stderr)
}
