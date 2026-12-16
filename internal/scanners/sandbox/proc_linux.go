//go:build linux

package sandbox

import (
	"os"
	"os/exec"
	"syscall"
)

// NetIsolationSupported reports CLONE_NEWNET support.
const NetIsolationSupported = true

// setProcAttrs puts the child in its own process group and, with isolateNet,
// its own network namespace. An unprivileged process may only create a
// network namespace inside a new user namespace, so a non-root parent also
// gets CLONE_NEWUSER with its own uid and gid mapped to themselves: file
// access is unchanged. Root needs no user namespace.
func setProcAttrs(cmd *exec.Cmd, isolateNet bool) {
	a := &syscall.SysProcAttr{Setpgid: true}
	if isolateNet {
		a.Cloneflags = syscall.CLONE_NEWNET
		if uid := os.Getuid(); uid != 0 {
			gid := os.Getgid()
			a.Cloneflags |= syscall.CLONE_NEWUSER
			a.UidMappings = []syscall.SysProcIDMap{{ContainerID: uid, HostID: uid, Size: 1}}
			a.GidMappings = []syscall.SysProcIDMap{{ContainerID: gid, HostID: gid, Size: 1}}
			a.GidMappingsEnableSetgroups = false
		}
	}
	cmd.SysProcAttr = a
}

// KillGroup kills cmd's whole process group.
func KillGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// Attach is a no-op here: Setpgid already groups the child.
func Attach(*exec.Cmd) error { return nil }
