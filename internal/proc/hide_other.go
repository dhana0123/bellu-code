//go:build !windows

package proc

import "os/exec"

// Hide prepares cmd so the child cannot write to the console the TUI draws
// on by detaching streams bound to the parent's console. Call before
// cmd.Start.
func Hide(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	detachStreams(cmd)
}
