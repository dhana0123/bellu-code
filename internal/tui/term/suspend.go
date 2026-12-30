package term

// SuspendSupported reports whether the platform has job control, so the
// process can be stopped with SIGTSTP and continued by the shell
// (Requirements 20.43 and 20.44).
func SuspendSupported(goos string) bool {
	switch goos {
	case "windows", "plan9", "js", "wasip1":
		return false
	}
	return true
}
