//go:build !windows

package tool

import (
	"os/exec"
	"syscall"
	"time"
)

// configureProcess puts the command in its own process group and makes
// cancellation send SIGTERM to the group, then SIGKILL after one second.
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		err := syscall.Kill(-pid, syscall.SIGTERM)
		time.AfterFunc(shellKillGrace, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
		return err
	}
}
