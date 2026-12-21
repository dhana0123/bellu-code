//go:build windows

package httpapi

import "os"

// Windows has no process groups or SIGHUP. The pty library does not start
// shells on Windows yet, so this only ends a process if one ever runs.

func hangupGroup(p *os.Process) { _ = p.Kill() }

func killGroup(p *os.Process) { _ = p.Kill() }
