//go:build unix

package plugin

import (
	"os/exec"
	"syscall"
)

// groupKill starts the plugin in its own process group.
func groupKill(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup kills the plugin and every process it started.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
