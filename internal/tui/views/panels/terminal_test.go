package panels

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"pgregory.net/rapid"
)

func TestScreenHandlesShellOutput(t *testing.T) {
	s := newScreen(20, 4)
	s.Write([]byte("\x1b[32muser@h\x1b[0m:~$ ls\r\nfile1  file2\r\n\x1b]0;title\x07$ "))
	got := s.Lines(false)
	if got[0] != "user@h:~$ ls" || got[1] != "file1  file2" || got[2] != "$" {
		t.Fatalf("lines %q", got)
	}
	s.Write([]byte("abc\b\b\x1b[Kz")) // backspace then erase to end of line
	if got := s.Lines(false)[2]; got != "$ az" {
		t.Fatalf("erase: %q", got)
	}
	s.Write([]byte("\x1b[2J\x1b[Hhi é\xe2")) // clear, home, text and half a rune
	s.Write([]byte("\x82\xac"))              // the rest of the euro sign
	if got := s.Lines(false)[0]; got != "hi é€" {
		t.Fatalf("clear/utf8: %q", got)
	}
	for i := 0; i < 6; i++ { // scrolling keeps the last rows
		s.Write([]byte("line\r\n"))
	}
	if got := s.Lines(false); got[0] != "line" || got[3] != "" {
		t.Fatalf("scroll %q", got)
	}
}

func TestScreenNeverEscapesTheGrid(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := newScreen(rapid.IntRange(1, 30).Draw(t, "cols"), rapid.IntRange(1, 10).Draw(t, "rows"))
		for i := 0; i < rapid.IntRange(1, 6).Draw(t, "chunks"); i++ {
			s.Write(rapid.SliceOfN(rapid.Byte(), 0, 64).Draw(t, "bytes"))
			if rapid.Bool().Draw(t, "resize") {
				s.resize(rapid.IntRange(1, 30).Draw(t, "c"), rapid.IntRange(1, 10).Draw(t, "r"))
			}
		}
		if s.r < 0 || s.r >= s.rows || s.c < 0 || s.c > s.cols || len(s.grid) != s.rows {
			t.Fatalf("cursor %d,%d outside %dx%d", s.r, s.c, s.cols, s.rows)
		}
		for _, l := range s.Lines(true) {
			if strings.ContainsRune(l, '\n') {
				t.Fatalf("newline in row %q", l)
			}
		}
	})
}

func TestKeyBytes(t *testing.T) {
	cases := map[string]string{
		"a": "a", "enter": "\r", "tab": "\t", "esc": "\x1b", "up": "\x1b[A", "backspace": "\x7f",
		"ctrl+c": "\x03", "ctrl+d": "\x04", "alt+b": "\x1bb", "shift+tab": "\x1b[Z", "pgup": "\x1b[5~", "f5": "\x1b[15~",
	}
	for in, want := range cases {
		if got := KeyBytes(ck(in)); got != want {
			t.Errorf("%s -> %q, want %q", in, got, want)
		}
	}
	if got := KeyBytes(dialogs.Key{Text: "pasted text"}); got != "pasted text" {
		t.Errorf("paste -> %q", got)
	}
}

func effKinds(t *Terminal) []string {
	var out []string
	for _, e := range t.Drain().Effects {
		out = append(out, string(e.Kind))
	}
	return out
}

func TestTerminalForwardsKeysSizeAndDetaches(t *testing.T) {
	tm := NewTerminal("s1@1", "s1", 60, 10, "ctrl+]")
	if got := effKinds(tm); len(got) != 1 || got[0] != string(EffTermAttach) {
		t.Fatalf("start effects %v", got)
	}
	id := tm.ID()
	// Keys before the attach finished are dropped, not queued behind a dead socket.
	tm.Key(ck("x"))
	if got := effKinds(tm); len(got) != 0 {
		t.Fatalf("keys while attaching: %v", got)
	}
	tm.Update(TermEvent{ID: id, Kind: TermAttached})
	if got := effKinds(tm); len(got) != 1 || got[0] != string(EffTermRead) {
		t.Fatalf("after attach %v", got)
	}
	tm.Update(TermEvent{ID: id, Kind: TermOutput, Data: []byte("$ ")})
	effKinds(tm)
	tm.Key(ck("l"))
	tm.Key(ck("s")) // while the first write is in flight: batched
	es := tm.Drain().Effects
	if len(es) != 1 || es[0].Kind != EffTermWrite || es[0].Args["data"] != "l" {
		t.Fatalf("writes %+v", es)
	}
	tm.Update(TermEvent{ID: id, Kind: TermWritten})
	es = tm.Drain().Effects
	if len(es) != 1 || es[0].Args["data"] != "s" {
		t.Fatalf("batched write %+v", es)
	}
	// A size change reaches the Core with the next drain.
	tm.Update(dialogs.Resized{Cols: 50, Rows: 12})
	es = tm.Drain().Effects
	if len(es) != 1 || es[0].Kind != EffTermResize || es[0].Args["cols"] != "50" || es[0].Args["rows"] != "10" {
		t.Fatalf("resize %+v", es)
	}
	if !strings.Contains(strings.Join(tm.Render(50, 12), "\n"), "$ ") {
		t.Fatal("output not drawn")
	}
	// Esc goes to the shell; the panel-close action detaches.
	tm.Update(TermEvent{ID: id, Kind: TermWritten})
	tm.Drain()
	tm.Key(ck("esc"))
	if es := tm.Drain().Effects; len(es) != 1 || es[0].Kind != EffTermWrite || es[0].Args["data"] != "\x1b" {
		t.Fatalf("esc not forwarded: %+v", es)
	}
	r := tm.Key(dialogs.Key{Chord: mustChord("ctrl+]"), Action: keys.ActTerminalClose})
	if !r.Done {
		t.Fatal("panel-close did not close")
	}
	if es := tm.Drain().Effects; len(es) != 1 || es[0].Kind != EffTermClose {
		t.Fatalf("detach %+v", es)
	}
}

func mustChord(s string) keys.Chord {
	c, err := keys.ParseChord(s)
	if err != nil {
		panic(err)
	}
	return c
}

func TestTerminalErrorsStayInThePanel(t *testing.T) {
	tm := NewTerminal("s1@2", "s1", 40, 6, "ctrl+]")
	tm.Drain()
	id := tm.ID()
	tm.Update(TermEvent{ID: id, Kind: TermFailed, Err: "session folder is not available"})
	if s := strings.Join(tm.Render(90, 10), "\n"); !strings.Contains(s, "Could not attach the terminal: session folder is not available") {
		t.Fatalf("attach error:\n%s", s)
	}
	tm.Key(ck("r"))
	es := tm.Drain().Effects
	if len(es) != 1 || es[0].Kind != EffTermAttach || tm.ID() == id || tm.Error() != "" {
		t.Fatalf("re-attach %+v id %s", es, tm.ID())
	}
	id = tm.ID()
	tm.Update(TermEvent{ID: id, Kind: TermAttached})
	tm.Drain()
	tm.Update(TermEvent{ID: id, Kind: TermClosed, Err: "websocket: close 1006"})
	if s := strings.Join(tm.Render(90, 10), "\n"); !strings.Contains(s, "The terminal connection dropped: websocket: close 1006") {
		t.Fatalf("drop error:\n%s", s)
	}
	// An event of an earlier attach changes nothing.
	tm.Update(TermEvent{ID: "s1@2#1", Kind: TermAttached})
	if tm.Attached() {
		t.Fatal("stale event applied")
	}
	if r := tm.Key(ck("esc")); !r.Done {
		t.Fatal("esc must close a detached panel")
	}
}
