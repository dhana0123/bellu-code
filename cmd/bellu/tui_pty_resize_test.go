//go:build !windows

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// Task 23.36: the Pane_Handle of the docked sidebar under a real terminal
// (Requirements 22.46 to 22.48). The test drives the built `bellu tui` through
// a pseudo terminal with SGR mouse sequences, as a terminal sends them, and
// reads the width the TUI saved in layout.json of its data directory.

// ptySessionCore answers what the TUI needs to open session s1 and show an
// empty conversation, and holds the event stream open.
func ptySessionCore(t *testing.T) *httptest.Server {
	t.Helper()
	const session = `{"id":"s1","title":"Fix the parser","project_id":"p1","agent":"build","directory":"/tmp","time_created":1,"time_updated":2}`
	mux := http.NewServeMux()
	mux.HandleFunc("/api/event", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	reply := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	mux.HandleFunc("/api/info", reply(`{"data":{}}`))
	mux.HandleFunc("/api/session/s1", reply(session))
	mux.HandleFunc("/api/session", reply(`{"data":[`+session+`]}`))
	mux.HandleFunc("/api/project", reply(`{"data":[{"id":"p1","root":"/tmp","name":"tmp","current":true}]}`))
	mux.HandleFunc("/", reply(`{"data":[]}`))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ptyHome returns the HOME the child process runs with.
func ptyHome(t *testing.T, p *ptyProc) string {
	t.Helper()
	home := ""
	for _, kv := range p.cmd.Env {
		if v, ok := strings.CutPrefix(kv, "HOME="); ok {
			home = v // the last entry wins, as it does for the child
		}
	}
	if home == "" {
		t.Fatal("the child has no HOME")
	}
	return home
}

// savedSidebarWidth reads sidebar_width from layout.json, 0 when absent.
func savedSidebarWidth(home string) int {
	raw, err := os.ReadFile(filepath.Join(home, ".local", "share", "bellu", "tui", "layout.json"))
	if err != nil {
		return 0
	}
	var l struct {
		Width int `json:"sidebar_width"`
	}
	if json.Unmarshal(raw, &l) != nil {
		return 0
	}
	return l.Width
}

// sgrMouse is one SGR mouse report at the 1-based cell (x, y). code is the
// button and motion bits (0 left, 32 motion with the left button down).
func sgrMouse(code, x, y int, release bool) []byte {
	end := "M"
	if release {
		end = "m"
	}
	return []byte("\x1b[<" + itoaPTY(code) + ";" + itoaPTY(x) + ";" + itoaPTY(y) + end)
}

func itoaPTY(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}

func TestTUIPTYPaneHandleDragSavesTheWidth(t *testing.T) {
	core := ptySessionCore(t)
	p := startPTY(t, "tui", "--url", core.URL, "--session", "s1")
	p.ready()
	// The sidebar docks from 100 columns; use 120x40 so the handle has room.
	if err := pty.Setsize(p.tty, &pty.Winsize{Rows: 40, Cols: 120}); err != nil {
		t.Fatal(err)
	}
	p.waitFor("the session view", 10*time.Second, func() bool { return strings.Contains(p.output(), "Fix the parser") })
	time.Sleep(300 * time.Millisecond)

	// <leader> b shows the sidebar.
	before := len(p.output())
	if _, err := p.tty.Write([]byte{0x18}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := p.tty.Write([]byte("b")); err != nil {
		t.Fatal(err)
	}
	p.waitFor("the sidebar", 5*time.Second, func() bool { return strings.Contains(p.output()[before:], "Changed files") })

	home := ptyHome(t, p)
	if w := savedSidebarWidth(home); w != 0 {
		t.Fatalf("layout.json holds %d before any drag", w)
	}

	// The default width is 32, so the handle is at 0-based column 32. Press on
	// it (1-based 33), move to column 48 and let go. Leaving the handle row on
	// the way must not stop the drag.
	const row = 11
	seq := [][]byte{
		sgrMouse(0, 33, row, false),
		sgrMouse(32, 40, row, false),
		sgrMouse(32, 49, row+9, false),
		sgrMouse(0, 49, row+9, true),
	}
	for _, s := range seq {
		if _, err := p.tty.Write(s); err != nil {
			t.Fatal(err)
		}
		time.Sleep(40 * time.Millisecond)
	}
	p.waitFor("the saved width", 5*time.Second, func() bool { return savedSidebarWidth(home) != 0 })
	if got := savedSidebarWidth(home); got != 48 {
		t.Fatalf("saved sidebar width %d, want 48 (the pointer column)", got)
	}

	// Two quick presses without motion bring the default width back and save it.
	for i := 0; i < 2; i++ {
		_, _ = p.tty.Write(sgrMouse(0, 49, row, false))
		time.Sleep(20 * time.Millisecond)
		_, _ = p.tty.Write(sgrMouse(0, 49, row, true))
		time.Sleep(20 * time.Millisecond)
	}
	p.waitFor("the default width saved again", 5*time.Second, func() bool { return savedSidebarWidth(home) == 32 })

	// Leave cleanly: the drag state does not keep the program from quitting.
	if _, err := p.tty.Write([]byte{0x18}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	_, _ = p.tty.Write([]byte("q"))
	if err := p.wait(5 * time.Second); exitCode(err) != 0 {
		t.Fatalf("exit %v", err)
	}
}
