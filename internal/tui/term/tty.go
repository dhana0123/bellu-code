package term

import (
	"fmt"
	"io"
	"os"
)

// NonTTYMessage is printed to stderr when stdin or stdout is not a terminal.
const NonTTYMessage = "bellu tui requires an interactive terminal on both standard input and standard output"

// IsTerminal reports whether f is a character device.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// CheckTTY returns 0 when both streams are terminals. Otherwise it prints NonTTYMessage
// to stderr, writes nothing to stdout, and returns exit code 1.
func CheckTTY(stdinTTY, stdoutTTY bool, stderr io.Writer) int {
	if stdinTTY && stdoutTTY {
		return 0
	}
	fmt.Fprintln(stderr, NonTTYMessage)
	return 1
}
