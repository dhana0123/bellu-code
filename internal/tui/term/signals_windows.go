//go:build windows

package term

import (
	"os"
	"os/signal"
	"syscall"
)

// ExitSignals lists the signals that end the TUI. The Go runtime reports Ctrl+C and
// Ctrl+Break as os.Interrupt, and console close, logoff and shutdown events as
// SIGTERM or SIGHUP.
func ExitSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}
}

// NotifyExit subscribes to ExitSignals and returns the channel and a cancel function.
func NotifyExit() (<-chan os.Signal, func()) {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, ExitSignals()...)
	return ch, func() { signal.Stop(ch) }
}
