package term

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestGuard(t *testing.T, out *bytes.Buffer, errBuf *bytes.Buffer, dir string, rawOff *int32) *Guard {
	return NewGuard(Config{
		Out: out, Stderr: errBuf, LogDir: dir, Mouse: true, Paste: true,
		EnterRaw: func() (func() error, error) {
			return func() error { atomic.AddInt32(rawOff, 1); return nil }, nil
		},
	})
}

func assertRestored(t *testing.T, out string, raw int32) {
	t.Helper()
	for _, s := range []string{SeqAltScreenOff, SeqCursorShow, SeqMouseOff, SeqPasteOff} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q in output", s)
		}
	}
	if raw != 1 {
		t.Errorf("raw restore calls = %d", raw)
	}
}

func TestRunNormalRestoresOnce(t *testing.T) {
	var out, errb bytes.Buffer
	var raw int32
	g := newTestGuard(t, &out, &errb, t.TempDir(), &raw)
	if code := g.Run(func() int { return 0 }); code != 0 {
		t.Fatal(code)
	}
	_ = g.Restore()
	assertRestored(t, out.String(), raw)
	if !strings.HasPrefix(out.String(), SeqAltScreenOn) {
		t.Error("alt screen not entered first")
	}
}

func TestPanicWritesLogAndRestores(t *testing.T) {
	var out, errb bytes.Buffer
	var raw int32
	dir := t.TempDir()
	g := newTestGuard(t, &out, &errb, dir, &raw)
	if code := g.Run(func() int { panic("boom") }); code != 1 {
		t.Fatal(code)
	}
	assertRestored(t, out.String(), raw)
	files, _ := filepath.Glob(filepath.Join(dir, "tui-panic-*.log"))
	if len(files) != 1 {
		t.Fatalf("log files: %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), "boom") || !strings.Contains(string(b), "goroutine") {
		t.Error("log lacks message or stack")
	}
	if !strings.Contains(errb.String(), files[0]) {
		t.Error("stderr lacks log path")
	}
}

func TestPanicLogFallbackToStderr(t *testing.T) {
	var out, errb bytes.Buffer
	var raw int32
	blocker := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocker, nil, 0o600)
	g := newTestGuard(t, &out, &errb, filepath.Join(blocker, "sub"), &raw)
	g.Run(func() int { panic("boom") })
	if !strings.Contains(errb.String(), "boom") || !strings.Contains(errb.String(), "goroutine") {
		t.Errorf("stderr: %q", errb.String())
	}
}

func TestSignalRestoresWithin500ms(t *testing.T) {
	var out, errb bytes.Buffer
	var raw int32
	g := newTestGuard(t, &out, &errb, t.TempDir(), &raw)
	_ = g.Enter()
	sigs := make(chan os.Signal, 1)
	exited := make(chan int, 1)
	g.WatchSignals(SignalConfig{Signals: sigs, Exit: func(c int) { exited <- c }})
	start := time.Now()
	sigs <- os.Interrupt
	select {
	case c := <-exited:
		if c == 0 {
			t.Error("exit code 0")
		}
	case <-time.After(RestoreDeadline):
		t.Fatal("no exit within 500 ms")
	}
	if time.Since(start) > RestoreDeadline {
		t.Error("too slow")
	}
	assertRestored(t, out.String(), raw)
}

type slowWriter struct{}

func (slowWriter) Write(p []byte) (int, error) {
	time.Sleep(200 * time.Millisecond)
	return len(p), nil
}

func TestRestoreTimeout(t *testing.T) {
	g := NewGuard(Config{Out: slowWriter{}, Deadline: 20 * time.Millisecond})
	_ = g.Enter()
	if err := g.Restore(); !errors.Is(err, ErrRestoreTimeout) {
		t.Fatal(err)
	}
}

func TestCheckTTY(t *testing.T) {
	var b bytes.Buffer
	if CheckTTY(true, true, &b) != 0 || b.Len() != 0 {
		t.Fatal("tty case")
	}
	if CheckTTY(true, false, &b) == 0 || !strings.Contains(b.String(), "interactive terminal") {
		t.Fatal("non-tty case")
	}
	f, _ := os.CreateTemp(t.TempDir(), "x")
	if IsTerminal(f) || IsTerminal(nil) {
		t.Fatal("regular file is not a terminal")
	}
}

func TestSizeGate(t *testing.T) {
	cases := []struct {
		c, r int
		ok   bool
	}{{60, 16, true}, {59, 16, false}, {60, 15, false}, {200, 50, true}, {0, 0, false}}
	for _, c := range cases {
		g := Gate{c.c, c.r}
		called := false
		got := g.Render(func() string { called = true; return "view" })
		if c.ok != (got == "view") || c.ok != called {
			t.Errorf("%dx%d: got %q called=%v", c.c, c.r, got, called)
		}
		if !c.ok && !strings.Contains(got, "60x16") {
			t.Errorf("warning lacks minimum: %q", got)
		}
	}
}

func TestNotify(t *testing.T) {
	var b bytes.Buffer
	_ = Notify(&b, func(string) string { return "" }, "T", "a;b")
	if b.String() != "\a\x1b]9;T: a b\a" {
		t.Errorf("%q", b.String())
	}
	b.Reset()
	_ = Notify(&b, func(k string) string {
		if k == "VTE_VERSION" {
			return "1"
		}
		return ""
	}, "T", "B")
	if b.String() != "\a\x1b]777;notify;T;B\a" {
		t.Errorf("%q", b.String())
	}
}

func fakeEnv(out *bytes.Buffer, env map[string]string, goos string, have map[string]bool, run Runner) ClipboardEnv {
	return ClipboardEnv{
		Out: out, GOOS: goos, Run: run,
		Getenv: func(k string) string { return env[k] },
		LookPath: func(n string) (string, error) {
			if have[n] {
				return n, nil
			}
			return "", exec.ErrNotFound
		},
	}
}

func TestCopyOSC52First(t *testing.T) {
	var out bytes.Buffer
	ran := false
	e := fakeEnv(&out, map[string]string{"TERM": "xterm-kitty"}, "linux", map[string]bool{"xclip": true},
		func(context.Context, string, []string, string) error { ran = true; return nil })
	m, err := Copy(e, "hi")
	if err != nil || m != "osc52" || ran || !strings.Contains(out.String(), "\x1b]52;c;aGk=\a") {
		t.Fatal(m, err, ran, out.String())
	}
}

func TestCopyFallsThroughCommands(t *testing.T) {
	var out bytes.Buffer
	var tried []string
	e := fakeEnv(&out, map[string]string{"TERM": "linux", "WAYLAND_DISPLAY": "w"}, "linux",
		map[string]bool{"wl-copy": true, "xclip": true},
		func(_ context.Context, n string, _ []string, _ string) error {
			tried = append(tried, n)
			if n == "wl-copy" {
				return errors.New("exit 1")
			}
			return nil
		})
	m, err := Copy(e, "hi")
	if err != nil || m != "xclip" || len(tried) != 2 || out.Len() != 0 {
		t.Fatal(m, err, tried)
	}
}

func TestCopyUnavailable(t *testing.T) {
	e := fakeEnv(&bytes.Buffer{}, map[string]string{"TERM": "dumb"}, "linux", nil, nil)
	start := time.Now()
	_, err := Copy(e, "hi")
	if !errors.Is(err, ErrClipboardUnavailable) || time.Since(start) > time.Second {
		t.Fatal(err)
	}
	e = fakeEnv(&bytes.Buffer{}, nil, "windows", map[string]bool{"clip.exe": true},
		func(context.Context, string, []string, string) error { return errors.New("bad") })
	if _, err := Copy(e, "x"); !errors.Is(err, ErrClipboardUnavailable) {
		t.Fatal(err)
	}
}

func TestCopyTimeoutBounded(t *testing.T) {
	e := fakeEnv(&bytes.Buffer{}, nil, "darwin", map[string]bool{"pbcopy": true},
		func(ctx context.Context, _ string, _ []string, _ string) error { <-ctx.Done(); return ctx.Err() })
	start := time.Now()
	if _, err := Copy(e, "x"); err == nil || time.Since(start) > time.Second {
		t.Fatal(err, time.Since(start))
	}
}

func TestEditorCommandAndEditText(t *testing.T) {
	env := func(k string) string { return map[string]string{"EDITOR": "ed -x"}[k] }
	cmd, err := EditorCommand(env, "linux", "/p")
	if err != nil || cmd.Args[0] != "ed" || cmd.Args[1] != "-x" || cmd.Args[2] != "/p" {
		t.Fatal(cmd, err)
	}
	cmd, _ = EditorCommand(func(string) string { return "" }, "windows", "p")
	if cmd.Args[0] != "notepad" {
		t.Fatal(cmd.Args)
	}
	got, err := EditText(env, "linux", "a", func(c *exec.Cmd) error {
		return os.WriteFile(c.Args[len(c.Args)-1], []byte("edited"), 0o600)
	})
	if err != nil || got != "edited" {
		t.Fatal(got, err)
	}
}
