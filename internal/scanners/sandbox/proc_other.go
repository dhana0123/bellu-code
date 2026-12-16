//go:build unix && !linux

package sandbox

import (
	"os/exec"
	"syscall"
)

// NetIsolationSupported is false: bellud records egress_not_enforced.
const NetIsolationSupported = false

func setProcAttrs(cmd *exec.Cmd, _ bool) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// KillGroup kills cmd's whole process group.
func KillGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// Attach is a no-op here: Setpgid already groups the child.
func Attach(*exec.Cmd) error { return nil }
