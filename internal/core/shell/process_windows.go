//go:build windows

package shell

import (
	"os/exec"
	"syscall"
)

// ConfigureProcess starts the command in a new process group. Windows has no
// SIGTERM for console children, so cancellation calls TerminateProcess
// (Process.Kill) immediately.
func ConfigureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	cmd.Cancel = func() error { return cmd.Process.Kill() }
}
