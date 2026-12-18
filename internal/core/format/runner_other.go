//go:build !unix

package format

import "os/exec"

// groupKill keeps the default cancel, which kills the formatter process.
func groupKill(*exec.Cmd) {}
