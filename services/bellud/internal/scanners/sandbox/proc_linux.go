//go:build linux

package sandbox

import (
	"os/exec"
	"syscall"
)

// NetIsolationSupported reports CLONE_NEWNET support.
const NetIsolationSupported = true

func setProcAttrs(cmd *exec.Cmd, isolateNet bool) {
	a := &syscall.SysProcAttr{Setpgid: true}
	if isolateNet {
		a.Cloneflags = syscall.CLONE_NEWNET
	}
	cmd.SysProcAttr = a
}

// KillGroup kills cmd's whole process group.
func KillGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// Attach is a no-op here: Setpgid already groups the child.
func Attach(*exec.Cmd) error { return nil }
