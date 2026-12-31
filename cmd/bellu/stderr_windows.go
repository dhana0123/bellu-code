//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// redirectStderr points the process standard error handle and os.Stderr at f,
// so writes through either path land in f instead of the console. The returned
// func restores both.
func redirectStderr(f *os.File) (restore func()) {
	prev := os.Stderr
	saved, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
	setOK := windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd())) == nil
	os.Stderr = f
	return func() {
		if setOK && err == nil {
			_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, saved)
		}
		os.Stderr = prev
	}
}
