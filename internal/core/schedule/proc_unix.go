//go:build unix

package schedule

import (
	"os/exec"
	"syscall"
)

// groupKill runs the check in its own process group and kills the whole
// group when the check is cancelled.
func groupKill(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
