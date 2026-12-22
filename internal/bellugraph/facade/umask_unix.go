//go:build !windows

package facade

import (
	"io/fs"
	"syscall"
)

// setUmask sets the process umask and returns the previous one.
func setUmask(m int) int { return syscall.Umask(m) }

// openToOthers reports whether mode grants any group or other access.
func openToOthers(m fs.FileMode) bool { return m.Perm()&0o077 != 0 }
