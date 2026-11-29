//go:build !unix

package codescan

import "os/exec"

const netIsolationSupported = false

func setProcAttrs(_ *exec.Cmd, _ bool) {}

func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
