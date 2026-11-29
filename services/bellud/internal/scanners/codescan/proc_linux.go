//go:build linux

package codescan

import (
	"os/exec"
	"syscall"
)

// netIsolationSupported is true where CLONE_NEWNET exists. Creating the
// namespace may still be refused at start time; the runner then falls back
// and warns.
const netIsolationSupported = true

func setProcAttrs(cmd *exec.Cmd, isolateNet bool) {
	a := &syscall.SysProcAttr{Setpgid: true}
	if isolateNet {
		a.Cloneflags = syscall.CLONE_NEWNET
	}
	cmd.SysProcAttr = a
}

// killGroup kills the whole process group of cmd.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
