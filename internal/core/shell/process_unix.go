//go:build !windows

package shell

import (
	"os/exec"
	"syscall"
	"time"
)

// ConfigureProcess puts the command in its own process group and makes
// cancellation send SIGTERM to the group, then SIGKILL after one second.
func ConfigureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		err := syscall.Kill(-pid, syscall.SIGTERM)
		time.AfterFunc(KillGrace, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
		return err
	}
}
