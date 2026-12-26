package app

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
)

func TestWhichKeyPanelShowsWhilePendingAndGoesAway(t *testing.T) {
	h, _ := newHome(t, Options{})
	h.Send(key("ctrl+x"))
	s := screen(h, 80, 24)
	// Titles may be cut at 80 columns, so only their start is checked.
	for _, want := range []string{"Leader", "New s", "Model"} {
		if !strings.Contains(s, want) {
			t.Fatalf("which-key panel lacks %q:\n%s", want, s)
		}
	}
	h.Send(key("z")) // cancelled by another key
	if s := screen(h, 80, 24); strings.Contains(s, "Leader: press a key") {
		t.Fatalf("panel stays after cancel:\n%s", s)
	}
	h.Send(key("ctrl+x"))
	h.Advance(keys.LeaderTimeout + time.Millisecond)
	if s := screen(h, 80, 24); strings.Contains(s, "Leader: press a key") {
		t.Fatalf("panel stays after the deadline:\n%s", s)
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
