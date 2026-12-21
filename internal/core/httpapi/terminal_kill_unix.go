//go:build !windows

package httpapi

import (
	"os"
	"syscall"
)

// The shell leads its own session (pty.Start sets it), so signalling the
// negative pid reaches the commands it started too.

func hangupGroup(p *os.Process) { _ = syscall.Kill(-p.Pid, syscall.SIGHUP) }

func killGroup(p *os.Process) { _ = syscall.Kill(-p.Pid, syscall.SIGKILL) }
