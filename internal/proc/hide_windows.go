//go:build windows

package proc

import (
	"os/exec"
	"syscall"
)

// createNoWindow is CREATE_NO_WINDOW: the child gets no console window.
const createNoWindow = 0x08000000

// Hide prepares cmd so the child cannot write to the console the TUI draws
// on: it adds CREATE_NO_WINDOW (keeping existing creation flags) and detaches
// streams bound to the parent's console. Call before cmd.Start.
func Hide(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
	detachStreams(cmd)
}
