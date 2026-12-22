//go:build windows

package facade

import "io/fs"

// setUmask is a no-op where umask does not exist.
func setUmask(m int) int { return m }

// openToOthers is always false on Windows. Go reports every directory as 0777
// and every writable file as 0666 there, because access is controlled by ACLs,
// not mode bits. The data dir lives in the user's profile, which Windows
// already limits to that user.
func openToOthers(fs.FileMode) bool { return false }
