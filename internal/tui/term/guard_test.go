package term

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTerm records every terminal operation in order.
type fakeTerm struct {
	mu     sync.Mutex
	events []string
	rawErr error
}

func (f *fakeTerm) add(e string) {
	f.mu.Lock()
	f.events = append(f.events, e)
	f.mu.Unlock()
}

func (f *fakeTerm) Write(p []byte) (int, error) {
	f.add("write:" + string(p))
	return len(p), nil
}

func (f *fakeTerm) enterRaw() (func() error, error) {
	if f.rawErr != nil {
		return nil, f.rawErr
	}
	f.add("raw-on")
	return func() error { f.add("raw-off"); return nil }, nil
}

func (f *fakeTerm) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

func (f *fakeTerm) count(prefix string) int {
	n := 0
	for _, e := range f.snapshot() {
		if strings.HasPrefix(e, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeTerm) guard(mouse, paste bool, extra func(*Config)) *Guard {
	cfg := Config{Out: f, Stderr: &bytes.Buffer{}, EnterRaw: f.enterRaw, Mouse: mouse, Paste: paste}
	if extra != nil {
		extra(&cfg)
	}
	return NewGuard(cfg)
}

// requireRestored checks the final terminal state: one restore write, then raw mode off.
func requireRestored(t *testing.T, f *fakeTerm) {
	t.Helper()
	ev := f.snapshot()
	if len(ev) < 3 || ev[0] != "raw-on" {
		t.Fatalf("events: %q", ev)
	}
	if f.count("raw-off") != 1 {
		t.Fatalf("raw-off count in %q", ev)
	}
	if ev[len(ev)-1] != "raw-off" {
		t.Errorf("raw mode must be released after the final write: %q", ev)
	}
	last := ev[len(ev)-2]
	for _, s := range []string{SeqMouseOff, SeqPasteOff, SeqCursorShow, SeqAltScreenOff} {
		if !strings.Contains(last, s) {
			t.Errorf("restore write lacks %q: %q", s, last)
		}
	}
	if !strings.HasSuffix(last, SeqAltScreenOff) {
		t.Errorf("alternate screen must be left last: %q", last)
	}
}

func TestEnterOnlyEnablesConfiguredModes(t *testing.T) {
	f := &fakeTerm{}
	g := f.guard(false, false, nil)
	if err := g.Enter(); err != nil {
		t.Fatal(err)
	}
	if err := g.Enter(); err != nil { // second Enter is a no-op
		t.Fatal(err)
	}
	if f.count("write:") != 1 {
		t.Fatalf("events: %q", f.snapshot())
	}
	w := f.snapshot()[1]
	if w != "write:"+SeqAltScreenOn {
		t.Errorf("got %q", w)
	}
}

func TestEnterRawFailureLeavesNothingToRestore(t *testing.T) {
	f := &fakeTerm{rawErr: errors.New("no tty")}
	g := f.guard(true, true, nil)
	if err := g.Enter(); err == nil {
		t.Fatal("expected error")
	}
	if err := g.Restore(); err != nil {
		t.Fatal(err)
	}
	if len(f.snapshot()) != 0 {
		t.Errorf("unexpected writes: %q", f.snapshot())
	}
}

func TestRunSetupFailureReturnsOne(t *testing.T) {
	f := &fakeTerm{rawErr: errors.New("no tty")}
	var errb bytes.Buffer
	g := f.guard(true, true, func(c *Config) { c.Stderr = &errb })
	ran := false
	if code := g.Run(func() int { ran = true; return 0 }); code != 1 || ran {
		t.Fatalf("code=%d ran=%v", code, ran)
	}
	if !strings.Contains(errb.String(), "terminal setup failed") {
		t.Errorf("stderr: %q", errb.String())
	}
}

func TestRestoreIsIdempotentAcrossExitPaths(t *testing.T) {
	f := &fakeTerm{}
	g := f.guard(true, true, nil)
	if code := g.Run(func() int { return 3 }); code != 3 {
		t.Fatal(code)
	}
	// A late signal or deferred call must not restore a second time.
	_ = g.Restore()
	_ = g.Restore()
	requireRestored(t, f)
	if f.count("write:"+SeqMouseOff) != 1 {
		t.Errorf("restore wrote more than once: %q", f.snapshot())
	}
}

func TestRestoreBeforeEnterIsNoop(t *testing.T) {
	f := &fakeTerm{}
	g := f.guard(true, true, nil)
	if err := g.Restore(); err != nil || len(f.snapshot()) != 0 {
		t.Fatal(err, f.snapshot())
	}
}

func TestEachExitSignalRestoresAndExitsNonZero(t *testing.T) {
	sigs := ExitSignals()
	if len(sigs) < 2 {
		t.Fatalf("exit signals: %v", sigs)
	}
	for _, sig := range sigs {
		t.Run(sig.String(), func(t *testing.T) {
			f := &fakeTerm{}
			g := f.guard(true, true, nil)
			if err := g.Enter(); err != nil {
				t.Fatal(err)
			}
			ch := make(chan os.Signal, 1)
			exited := make(chan int, 1)
			var order []string
			var omu sync.Mutex
			g.WatchSignals(SignalConfig{
				Signals: ch,
				OnSignal: func(s os.Signal) {
					omu.Lock()
					order = append(order, "onsignal:"+s.String())
					omu.Unlock()
					// Terminal must already be restored when the hook runs.
					if f.count("raw-off") != 1 {
						t.Error("OnSignal ran before restore")
					}
				},
				Exit: func(c int) { exited <- c },
			})
			start := time.Now()
			ch <- sig
			select {
			case c := <-exited:
				if c == 0 {
					t.Error("exit code 0")
				}
			case <-time.After(RestoreDeadline):
				t.Fatal("no exit within 500 ms")
			}
			if time.Since(start) > RestoreDeadline {
				t.Error("restore too slow")
			}
			requireRestored(t, f)
			omu.Lock()
			defer omu.Unlock()
			if len(order) != 1 || order[0] != "onsignal:"+sig.String() {
				t.Errorf("order: %v", order)
			}
		})
	}
}

func TestSignalWithStuckTerminalStillExitsWithinDeadline(t *testing.T) {
	g := NewGuard(Config{Out: slowWriter{}, Stderr: &bytes.Buffer{}, Deadline: 50 * time.Millisecond})
	_ = g.Enter()
	ch := make(chan os.Signal, 1)
	exited := make(chan int, 1)
	g.WatchSignals(SignalConfig{Signals: ch, Exit: func(c int) { exited <- c }})
	start := time.Now()
	ch <- os.Interrupt
	select {
	case c := <-exited:
		if c == 0 {
			t.Error("exit code 0")
		}
	case <-time.After(RestoreDeadline):
		t.Fatal("process did not exit within 500 ms")
	}
	if time.Since(start) > 150*time.Millisecond {
		t.Errorf("exit took %v", time.Since(start))
	}
}

func TestStoppedWatcherIgnoresSignals(t *testing.T) {
	f := &fakeTerm{}
	g := f.guard(true, true, nil)
	_ = g.Enter()
	ch := make(chan os.Signal, 1)
	exited := make(chan int, 1)
	stop := g.WatchSignals(SignalConfig{Signals: ch, Exit: func(c int) { exited <- c }})
	stop()
	stop() // idempotent
	ch <- os.Interrupt
	select {
	case <-exited:
		t.Fatal("stopped watcher exited")
	case <-time.After(50 * time.Millisecond):
	}
	if f.count("raw-off") != 0 {
		t.Error("stopped watcher restored the terminal")
	}
}

func TestPanicRestoresBeforeReportingAndReturnsOne(t *testing.T) {
	f := &fakeTerm{}
	var errb bytes.Buffer
	g := f.guard(true, true, func(c *Config) { c.Stderr = &errb; c.LogDir = t.TempDir() })
	code := g.Run(func() int { panic(errors.New("kaboom")) })
	if code != 1 {
		t.Fatal(code)
	}
	requireRestored(t, f)
	if !strings.Contains(errb.String(), "kaboom") {
		t.Errorf("stderr: %q", errb.String())
	}
}

func TestRunRestoreTimeoutDoesNotHangQuit(t *testing.T) {
	g := NewGuard(Config{Out: slowWriter{}, Stderr: &bytes.Buffer{}, Deadline: 20 * time.Millisecond})
	// Enter writes through the slow writer too; only the quit path is bounded.
	_ = g.Enter()
	start := time.Now()
	if code := g.Run(func() int { return 0 }); code != 0 {
		t.Fatal(code)
	}
	if time.Since(start) > 150*time.Millisecond {
		t.Errorf("quit took %v", time.Since(start))
	}
	// The timeout result is remembered for later callers.
	if err := g.Restore(); !errors.Is(err, ErrRestoreTimeout) {
		t.Fatal(err)
	}
}

func TestSizeGateTransitionsRetainState(t *testing.T) {
	state := "draft"
	view := func() string { return "view:" + state }
	steps := []struct {
		cols, rows int
		wantView   bool
	}{
		{120, 40, true},
		{60, 16, true}, // exactly at the minimum
		{59, 16, false},
		{60, 15, false},
		{59, 15, false}, // below on both axes
		{60, 16, true},  // back at the minimum
		{61, 17, true},  // above
		{30, 8, false},
		{200, 50, true},
	}
	for _, s := range steps {
		g := Gate{Cols: s.cols, Rows: s.rows}
		if g.Show() == s.wantView {
			t.Errorf("%dx%d: Show=%v", s.cols, s.rows, g.Show())
		}
		got := g.Render(view)
		if s.wantView && got != "view:draft" {
			t.Errorf("%dx%d: got %q", s.cols, s.rows, got)
		}
		if !s.wantView && got != SizeWarning(s.cols, s.rows) {
			t.Errorf("%dx%d: got %q", s.cols, s.rows, got)
		}
		if SizeOK(s.cols, s.rows) != s.wantView {
			t.Errorf("%dx%d: SizeOK mismatch", s.cols, s.rows)
		}
	}
	if state != "draft" {
		t.Error("state changed while gated")
	}
}

func TestSizeWarningNamesCurrentAndMinimumSize(t *testing.T) {
	w := Gate{Cols: 40, Rows: 10}.Warning()
	if !strings.Contains(w, "40x10") || !strings.Contains(w, "60x16") {
		t.Errorf("warning: %q", w)
	}
}
