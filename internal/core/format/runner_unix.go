//go:build unix

package format

import (
	"os/exec"
	"syscall"
)

// groupKill starts cmd in its own process group and makes a cancel kill the
// whole group, so children of the formatter stop with it.
func groupKill(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
