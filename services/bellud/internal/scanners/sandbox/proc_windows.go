//go:build windows

package sandbox

import "os/exec"

// NetIsolationSupported is false: bellud records egress_not_enforced.
const NetIsolationSupported = false

func setProcAttrs(*exec.Cmd, bool) {}

// KillGroup kills the child process.
func KillGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
