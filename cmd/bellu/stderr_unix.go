//go:build !windows

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// redirectStderr points file descriptor 2 and os.Stderr at f, so writes through
// either path land in f instead of the terminal. The returned func restores
// both.
func redirectStderr(f *os.File) (restore func()) {
	prev := os.Stderr
	saved, err := unix.Dup(2)
	duped := err == nil && unix.Dup2(int(f.Fd()), 2) == nil
	os.Stderr = f
	return func() {
		if duped {
			_ = unix.Dup2(saved, 2)
		}
		if err == nil {
			_ = unix.Close(saved)
		}
		os.Stderr = prev
	}
}
