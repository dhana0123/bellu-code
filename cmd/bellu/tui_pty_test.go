//go:build !windows

package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// These tests run the real `bellu tui` binary (built once by TestMain in
// integration_test.go) inside a pseudo terminal against a fake Core.
//
// Not covered here: the panic path needs a hook in product code, which is
// deliberately not added; it is covered at unit level by
// internal/tui/term/guard_test.go. The terminal panel against a fake
// WebSocket is covered by internal/tui/app/panel_effects_test.go.

const (
	altOn  = "\x1b[?1049h"
	altOff = "\x1b[?1049l"
)

// ptyFakeCore answers just enough of the Core API for the TUI to reach its first
// frame, and holds the event stream open.
func ptyFakeCore(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/event", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{}}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"not found"}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ptyProc is a bellu process attached to a pseudo terminal.
type ptyProc struct {
	t    *testing.T
	cmd  *exec.Cmd
	tty  *os.File
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{}
	exit error
}

func startPTY(t *testing.T, args ...string) *ptyProc {
	t.Helper()
	if testing.Short() || bellud == "" {
		t.Skip("PTY test skipped in -short mode")
	}
	cmd := exec.Command(bellud, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "XDG_CONFIG_HOME=", "XDG_DATA_HOME=",
		"TERM=xterm-256color", "NO_COLOR=")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 100})
	if err != nil {
		t.Fatalf("start pty: %v", err)
	}
	p := &ptyProc{t: t, cmd: cmd, tty: f, done: make(chan struct{})}
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				p.mu.Lock()
				p.out.Write(buf[:n])
				p.mu.Unlock()
			}
			if err != nil {
				break
			}
		}
	}()
	go func() {
		p.exit = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-p.done
		_ = f.Close()
	})
	return p
}

func (p *ptyProc) output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

func (p *ptyProc) size() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.Len()
}

// waitFor polls until cond holds or the timeout passes.
func (p *ptyProc) waitFor(what string, timeout time.Duration, cond func() bool) time.Duration {
	p.t.Helper()
	start := time.Now()
	for time.Since(start) < timeout {
		if cond() {
			return time.Since(start)
		}
		time.Sleep(5 * time.Millisecond)
	}
	p.t.Fatalf("timed out after %s waiting for %s; output=%q", timeout, what, p.output())
	return 0
}

// ready waits until the program is on the alternate screen and has drawn.
func (p *ptyProc) ready() {
	p.t.Helper()
	p.waitFor("alternate screen enter", 20*time.Second, func() bool { return strings.Contains(p.output(), altOn) })
	p.waitFor("first frame", 10*time.Second, func() bool {
		o := p.output()
		return len(o)-strings.Index(o, altOn) > len(altOn)+20
	})
	time.Sleep(300 * time.Millisecond) // let the input reader start
}

func (p *ptyProc) wait(timeout time.Duration) error {
	p.t.Helper()
	select {
	case <-p.done:
		return p.exit
	case <-time.After(timeout):
		p.t.Fatalf("process did not exit within %s; output=%q", timeout, p.output())
		return nil
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func TestTUIPTYQuitRestoresTerminal(t *testing.T) {
	core := ptyFakeCore(t)
	p := startPTY(t, "tui", "--url", core.URL)
	p.ready()
	// Leader (ctrl+x) then q.
	if _, err := p.tty.Write([]byte{0x18}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := p.tty.Write([]byte("q")); err != nil {
		t.Fatal(err)
	}
	err := p.wait(5 * time.Second)
	if exitCode(err) != 0 {
		t.Fatalf("exit=%v output=%q", err, p.output())
	}
	o := p.output()
	if !strings.Contains(o, altOff) || strings.LastIndex(o, altOff) < strings.Index(o, altOn) {
		t.Fatalf("alternate screen not restored: %q", o)
	}
}

func TestTUIPTYSignalsRestoreWithin500ms(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			core := ptyFakeCore(t)
			p := startPTY(t, "tui", "--url", core.URL)
			p.ready()
			start := time.Now()
			if err := p.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			p.waitFor("alternate screen restore", 500*time.Millisecond, func() bool {
				return strings.Contains(p.output(), altOff)
			})
			err := p.wait(500*time.Millisecond - time.Since(start) + time.Second)
			if exitCode(err) == 0 {
				t.Fatalf("want non-zero exit after %v, got %v", sig, err)
			}
		})
	}
}

func TestTUIPTYResizeDrawsNewFrame(t *testing.T) {
	core := ptyFakeCore(t)
	p := startPTY(t, "tui", "--url", core.URL)
	p.ready()
	time.Sleep(300 * time.Millisecond) // let the first frames settle
	before := p.size()
	if err := pty.Setsize(p.tty, &pty.Winsize{Rows: 40, Cols: 120}); err != nil {
		t.Fatal(err)
	}
	p.waitFor("a frame after resize", 3*time.Second, func() bool { return p.size() > before })
}

func TestTUIPTYConnectTimeoutNamesAddress(t *testing.T) {
	const url = "http://127.0.0.1:1"
	p := startPTY(t, "tui", "--url", url)
	start := time.Now()
	err := p.wait(15 * time.Second)
	if exitCode(err) == 0 {
		t.Fatalf("want non-zero exit, got %v", err)
	}
	if d := time.Since(start); d > 12*time.Second {
		t.Fatalf("took %s", d)
	}
	o := p.output()
	if !strings.Contains(o, "127.0.0.1:1") {
		t.Fatalf("address missing from output: %q", o)
	}
	if strings.Contains(o, altOn) {
		t.Fatalf("entered the alternate screen before connecting: %q", o)
	}
}

func TestTUINonTerminalExits(t *testing.T) {
	if testing.Short() || bellud == "" {
		t.Skip("skipped in -short mode")
	}
	var out, errOut bytes.Buffer
	cmd := exec.Command(bellud, "tui", "--url", "http://127.0.0.1:1")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if exitCode(err) == 0 {
		t.Fatalf("want non-zero exit, got %v", err)
	}
	if !strings.Contains(errOut.String(), "interactive terminal") {
		t.Fatalf("stderr=%q", errOut.String())
	}
	if strings.Contains(out.String()+errOut.String(), "\x1b") {
		t.Fatalf("control sequence on a non-terminal: %q %q", out.String(), errOut.String())
	}
}
