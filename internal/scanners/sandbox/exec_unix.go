//go:build !windows

package sandbox

import "os"

// ExeName is the file name of an executable called name on this platform.
func ExeName(name string) string { return name }

// IsExecutable reports whether path is a regular file with an execute bit.
func IsExecutable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}
