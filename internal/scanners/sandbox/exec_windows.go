//go:build windows

package sandbox

import (
	"os"
	"path/filepath"
	"strings"
)

// ExeName is the file name of an executable called name on this platform.
func ExeName(name string) string {
	if strings.EqualFold(filepath.Ext(name), ".exe") {
		return name
	}
	return name + ".exe"
}

// IsExecutable reports whether path is a regular .exe file. Windows has no
// execute permission bits (os.Stat reports 0666 or 0444), so the extension
// decides.
func IsExecutable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".exe")
}
