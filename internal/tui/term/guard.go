package term

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
)

// Terminal control sequences used by the guard.
const (
	SeqAltScreenOn   = "\x1b[?1049h"
	SeqAltScreenOff  = "\x1b[?1049l"
	SeqCursorShow    = "\x1b[?25h"
	SeqCursorHide    = "\x1b[?25l"
	SeqMouseOn       = "\x1b[?1000h\x1b[?1002h\x1b[?1006h"
	SeqMouseOff      = "\x1b[?1006l\x1b[?1002l\x1b[?1000l\x1b[?1003l"
	SeqPasteOn       = "\x1b[?2004h"
	SeqPasteOff      = "\x1b[?2004l"
	SeqResetStyle    = "\x1b[0m"
	RestoreDeadline  = 500 * time.Millisecond
	panicLogFilename = "tui-panic-%s.log"
)

// ErrRestoreTimeout reports that restoring the terminal exceeded RestoreDeadline.
var ErrRestoreTimeout = errors.New("terminal restore exceeded 500 ms")

// Config wires a Guard to its environment. Every field is optional except Out.
type Config struct {
	// Out receives control sequences (normally os.Stdout).
	Out io.Writer
	// Stderr receives the panic log path or the fallback message (default os.Stderr).
	Stderr io.Writer
	// EnterRaw puts the terminal in raw mode and returns the restore function.
	EnterRaw func() (restore func() error, err error)
	// LogDir is the data directory that holds the panic log.
	LogDir string
	// Mouse and Paste select which input modes Enter turns on.
	Mouse bool
	Paste bool
	// Now supplies the clock (default time.Now).
	Now func() time.Time
	// Deadline overrides RestoreDeadline (tests only).
	Deadline time.Duration
}

// Guard owns the terminal state of one TUI run and restores it exactly once.
type Guard struct {
	cfg     Config
	mu      sync.Mutex
	entered bool
	done    bool
	rawOff  func() error
	result  error
}

// NewGuard returns a guard for cfg.
func NewGuard(cfg Config) *Guard {
	if cfg.Stderr == nil {
		cfg.Stderr = os.Stderr
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Deadline <= 0 {
		cfg.Deadline = RestoreDeadline
	}
	return &Guard{cfg: cfg}
}

// Enter switches to the alternate screen, enables raw mode and the selected input modes.
func (g *Guard) Enter() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.entered {
		return nil
	}
	g.entered = true
	if g.cfg.EnterRaw != nil {
		off, err := g.cfg.EnterRaw()
		if err != nil {
			g.entered = false
			return fmt.Errorf("enter raw mode: %w", err)
		}
		g.rawOff = off
	}
	seq := SeqAltScreenOn
	if g.cfg.Mouse {
		seq += SeqMouseOn
	}
	if g.cfg.Paste {
		seq += SeqPasteOn
	}
	if _, err := io.WriteString(g.cfg.Out, seq); err != nil {
		return err
	}
	return nil
}

// Restore undoes everything Enter did. It is idempotent and safe from any goroutine.
// It returns ErrRestoreTimeout if the work did not finish within the deadline.
func (g *Guard) Restore() error {
	g.mu.Lock()
	if g.done || !g.entered {
		err := g.result
		g.mu.Unlock()
		return err
	}
	g.done = true
	rawOff := g.rawOff
	g.mu.Unlock()

	finished := make(chan error, 1)
	go func() {
		// Input modes and cursor first, screen last, raw mode after the final write.
		seq := SeqMouseOff + SeqPasteOff + SeqResetStyle + SeqCursorShow + SeqAltScreenOff
		_, werr := io.WriteString(g.cfg.Out, seq)
		var rerr error
		if rawOff != nil {
			rerr = rawOff()
		}
		finished <- errors.Join(werr, rerr)
	}()
	var err error
	select {
	case err = <-finished:
	case <-time.After(g.cfg.Deadline):
		err = ErrRestoreTimeout
	}
	g.mu.Lock()
	g.result = err
	g.mu.Unlock()
	return err
}

// Run executes fn between Enter and Restore. A panic restores the terminal, writes the
// message and stack to the panic log and returns exit code 1. Otherwise it returns fn's code.
func (g *Guard) Run(fn func() int) (code int) {
	if err := g.Enter(); err != nil {
		fmt.Fprintf(g.cfg.Stderr, "terminal setup failed: %v\n", err)
		_ = g.Restore()
		return 1
	}
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			_ = g.Restore()
			g.ReportPanic(r, stack)
			code = 1
		}
	}()
	code = fn()
	_ = g.Restore()
	return code
}

// ReportPanic writes the error and stack under LogDir and prints the path to stderr.
// If the log cannot be written, it prints the message and stack to stderr instead.
func (g *Guard) ReportPanic(v any, stack []byte) (logPath string) {
	body := fmt.Sprintf("panic: %v\n\n%s", v, stack)
	if g.cfg.LogDir != "" {
		if err := os.MkdirAll(g.cfg.LogDir, 0o700); err == nil {
			name := fmt.Sprintf(panicLogFilename, g.cfg.Now().UTC().Format("20060102T150405.000000000Z"))
			p := filepath.Join(g.cfg.LogDir, name)
			if err := os.WriteFile(p, []byte(body), 0o600); err == nil {
				fmt.Fprintf(g.cfg.Stderr, "bellu tui crashed: %v\nlog: %s\n", v, p)
				return p
			}
		}
	}
	fmt.Fprintf(g.cfg.Stderr, "bellu tui crashed (log could not be written):\n%s", body)
	return ""
}

// Handler is invoked by WatchSignals before the terminal is restored.
type SignalConfig struct {
	// Signals delivers raw signals (see Notify in signals_*.go).
	Signals <-chan os.Signal
	// OnSignal runs first, for example to stop the embedded Core. Optional.
	OnSignal func(os.Signal)
	// Exit terminates the process (default os.Exit).
	Exit func(int)
}

// WatchSignals starts a goroutine that restores the terminal on the first signal and
// exits non-zero. It returns a function that stops the watcher.
func (g *Guard) WatchSignals(sc SignalConfig) (stop func()) {
	exit := sc.Exit
	if exit == nil {
		exit = os.Exit
	}
	quit := make(chan struct{})
	var once sync.Once
	go func() {
		select {
		case sig := <-sc.Signals:
			// A stop that happened before the signal arrived wins, even when
			// both channels were ready at the same time.
			select {
			case <-quit:
				return
			default:
			}
			// Restore first so the 500 ms budget holds even if OnSignal is slow.
			_ = g.Restore()
			if sc.OnSignal != nil {
				sc.OnSignal(sig)
			}
			exit(1)
		case <-quit:
		}
	}()
	return func() { once.Do(func() { close(quit) }) }
}
