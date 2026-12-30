package app

import (
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
)

func TestWhichKeyPanelOpensOnChordOrTimeoutOnly(t *testing.T) {
	h, _ := newHome(t, Options{})
	h.Send(key("ctrl+x"))
	if s := screen(h, 80, 24); strings.Contains(s, "Leader: press a key") || strings.Contains(s, "waiting for key") {
		t.Fatalf("panel drawn before the timeout:\n%s", s)
	}
	h.Advance(keys.LeaderTimeout + time.Millisecond)
	s := screen(h, 80, 24)
	for _, want := range []string{"Leader", "New session", "Switch model"} {
		if !strings.Contains(s, want) {
			t.Fatalf("which-key panel lacks %q after the timeout:\n%s", want, s)
		}
	}
	h.Advance(10 * time.Second)
	if !strings.Contains(screen(h, 80, 24), "Leader: press a key") {
		t.Fatal("panel closed without a key")
	}
	h.Send(key("esc"))
	if s := screen(h, 80, 24); strings.Contains(s, "Leader: press a key") {
		t.Fatalf("panel stays after esc:\n%s", s)
	}
	h.Send(key("ctrl+alt+k"))
	if !strings.Contains(screen(h, 80, 24), "Leader: press a key") {
		t.Fatal("which-key chord did not open the panel")
	}
	h.Send(key("ctrl+alt+k"))
	if s := screen(h, 80, 24); strings.Contains(s, "Leader: press a key") {
		t.Fatalf("which-key chord did not close the panel:\n%s", s)
	}
}

func TestLeaderPendingDimsSwallowsAndCancels(t *testing.T) {
	h, _ := newHome(t, Options{})
	typeText(h, "hi")
	h.Send(key("ctrl+x"))
	if !h.m.env().LeaderPending {
		t.Fatal("the views are not told that the leader is pending")
	}
	h.Send(key("z")) // matches no sequence: swallowed
	if h.m.env().LeaderPending || strings.Contains(h.m.comp.Display(), "z") {
		t.Fatalf("unmatched key not swallowed: %q", h.m.comp.Display())
	}
	for _, k := range []string{"esc", "backspace"} {
		h.Send(key("ctrl+x"))
		h.Send(key(k))
		h.Send(key("z"))
		if h.m.env().LeaderPending || strings.Contains(h.m.comp.Display(), "z") {
			t.Fatalf("%s did not end the pending state", k)
		}
	}
}

func TestWhichKeyTogglesAndLeaderTimeoutPref(t *testing.T) {
	p := prefs.Default()
	p.Ext = map[string]any{prefs.KeyLeaderTimeout: 500}
	h, _ := newHome(t, Options{Prefs: p})
	h.Send(key("ctrl+x"))
	h.Advance(300 * time.Millisecond)
	if strings.Contains(screen(h, 80, 24), "Leader: press a key") {
		t.Fatalf("panel opened before leader.timeout: %v %v\n%s", h.m.mach.Timeout(), h.m.mach.Deadline(), screen(h, 80, 24))
	}
	h.Advance(300 * time.Millisecond)
	if !strings.Contains(screen(h, 80, 24), "Leader: press a key") {
		t.Fatal("panel did not open at leader.timeout")
	}
	h.Send(key("ctrl+alt+shift+p"))
	if !strings.Contains(screen(h, 80, 24), "ctrl+x …") {
		t.Fatal("pending preview not shown")
	}
}

func TestWhichKeyFullTitlesAtMinimumSize(t *testing.T) {
	res, _ := keys.Resolve(keys.Defaults(), nil)
	comps := res.Completions(keys.CtxSession)
	for _, size := range [][2]int{{60, 15}, {80, 23}, {140, 39}} {
		for _, rows := range []bool{false, true} {
			s := strings.Join(WhichKeyLines(comps, size[0], size[1], rows), "\n")
			if strings.Contains(s, "…") {
				t.Fatalf("%v rows-first=%v: a title is cut:\n%s", size, rows, s)
			}
			for _, e := range whichKeyEntries(comps) {
				if !strings.Contains(s, e.Title) {
					t.Fatalf("%v: %q missing:\n%s", size, e.Title, s)
				}
			}
		}
	}
}

func TestWhichKeyLinesFitTheBox(t *testing.T) {
	var comps []keys.Completion
	for _, c := range "abcdefghijklmnopqrstuvwxyz" {
		comps = append(comps, keys.Completion{Key: string(c), Title: "Action " + string(c) + " with a long title"})
	}
	for _, size := range [][2]int{{80, 24}, {120, 40}, {30, 6}} {
		lines := WhichKeyLines(comps, size[0], size[1])
		if len(lines) == 0 || len(lines) > size[1] {
			t.Fatalf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if render.Width(l) > size[0] {
				t.Fatalf("%v: line wider than the box: %q", size, l)
			}
		}
	}
	if WhichKeyLines(nil, 80, 24) != nil {
		t.Fatal("empty list drew a panel")
	}
}

// Requirement 21 (extra fix): a cut title never touches the next column, and
// the keys of a column line up.
func TestWhichKeyColumnsKeepAGapAndAlignKeys(t *testing.T) {
	var comps []keys.Completion
	for i, k := range []string{"a", "b", "ctrl+z", "enter", "down", "c", "d", "e", "f", "g", "h", "right"} {
		comps = append(comps, keys.Completion{Key: k, Title: "A long action title number " + string(rune('A'+i))})
	}
	lines := WhichKeyLines(comps, 60, 6) // 4 rows: 3 columns
	if len(lines) != 6 {
		t.Fatalf("%d lines", len(lines))
	}
	body := lines[1:5]
	for _, l := range body {
		if render.Width(l) != 60 {
			t.Fatalf("line is %d cells wide: %q", render.Width(l), l)
		}
		if regexp.MustCompile(`…\S`).MatchString(l) {
			t.Fatalf("a cut title touches the next column: %q", l)
		}
	}
	// The titles of one column start in the same cell.
	col := func(l string) int { return strings.Index(l, "A long") }
	if col(body[0]) < 0 || col(body[0]) != col(body[1]) {
		t.Fatalf("titles of the first column are not aligned:\n%s", strings.Join(body, "\n"))
	}
}

func TestLeaderEscAndUnmatchedKeyLeaveComposerUnchanged(t *testing.T) {
	h, _ := newHome(t, Options{})
	typeText(h, "hello")
	want := h.m.comp.Display()
	for _, k := range []string{"esc", "z"} {
		h.Send(key("ctrl+x"))
		h.Send(key(k))
		if got := h.m.comp.Display(); got != want {
			t.Fatalf("composer changed after leader+%s: %q want %q", k, got, want)
		}
		if h.m.env().LeaderPending {
			t.Fatalf("leader still pending after %s", k)
		}
	}
}
