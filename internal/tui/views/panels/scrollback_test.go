package panels

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// attachedTerminal returns a panel with an attached tab and the effects drained.
func attachedTerminal(t *testing.T, cols, rows int) *Terminal {
	t.Helper()
	tm := NewTerminal("s1@1", "s1", cols, rows, "ctrl+]")
	tm.Drain()
	tm.Update(TermEvent{ID: tm.ID(), Kind: TermAttached})
	tm.Drain()
	return tm
}

func output(tm *Terminal, s string) {
	tm.Update(TermEvent{ID: tm.ID(), Kind: TermOutput, Data: []byte(s)})
	tm.Drain()
}

func lines(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "line %d\r\n", i)
	}
	return b.String()
}

func TestPageKeysAndWheelScrollTheScrollback(t *testing.T) {
	tm := attachedTerminal(t, 30, 6)
	output(tm, lines(40))
	if r := tm.Render(70, 8); strings.Contains(strings.Join(r, "\n"), "scrollback") {
		t.Fatalf("indicator at the bottom:\n%s", strings.Join(r, "\n"))
	}
	bottom := tm.Lines()
	tm.Key(ck("pgup"))
	if got := strings.Join(tm.Render(70, 8), "\n"); !strings.Contains(got, "scrollback 5/35") {
		t.Fatalf("page up:\n%s", got)
	}
	if fmt.Sprint(tm.tab().scr.Lines(false)) == fmt.Sprint(bottom) {
		t.Fatal("the view did not move")
	}
	for _, e := range tm.Drain().Effects {
		if e.Kind == EffTermWrite {
			t.Fatalf("a scroll key reached the shell: %+v", e)
		}
	}
	tm.Key(ck("pgup"))
	tm.Key(ck("pgdn"))
	if got := tm.tab().scr.ScrollIndicator(); got != "scrollback 5/35" {
		t.Fatalf("after pgup, pgup, pgdn: %q", got)
	}
	tm.Mouse(dialogs.Mouse{Wheel: -1}) // wheel up
	if got := tm.tab().scr.ScrollIndicator(); got != "scrollback 8/35" {
		t.Fatalf("wheel up: %q", got)
	}
	for i := 0; i < 3; i++ {
		tm.Mouse(dialogs.Mouse{Wheel: 1})
	}
	if tm.tab().scr.Scrolled() {
		t.Fatalf("the wheel must stop at the bottom: %q", tm.tab().scr.ScrollIndicator())
	}
	for i := 0; i < 100; i++ {
		tm.Key(ck("pgup"))
	}
	if got := tm.tab().scr.ScrollIndicator(); got != "scrollback 35/35" {
		t.Fatalf("the view must stop at the top: %q", got)
	}
}

func TestScrolledViewReturnsToTheBottomOnOutputOrKey(t *testing.T) {
	tm := attachedTerminal(t, 30, 6)
	output(tm, lines(40))
	tm.Key(ck("pgup"))
	output(tm, "more\r\n")
	if tm.tab().scr.Scrolled() {
		t.Fatal("output must return the view to the bottom")
	}
	tm.Key(ck("pgup"))
	tm.Key(ck("x"))
	if tm.tab().scr.Scrolled() {
		t.Fatal("a key must return the view to the bottom")
	}
	es := tm.Drain().Effects
	if len(es) != 1 || es[0].Kind != EffTermWrite || es[0].Args["data"] != "x" {
		t.Fatalf("the key must still reach the shell: %+v", es)
	}
}

func TestFullScreenProgramGetsThePageKeysAndNoScrollback(t *testing.T) {
	tm := attachedTerminal(t, 30, 6)
	output(tm, lines(20)+"\x1b[?1049h")
	tm.Key(ck("pgup"))
	es := tm.Drain().Effects
	if len(es) != 1 || es[0].Args["data"] != "\x1b[5~" {
		t.Fatalf("page up must reach the program: %+v", es)
	}
	tm.Mouse(dialogs.Mouse{Wheel: -1})
	if tm.tab().scr.Scrolled() {
		t.Fatal("wheel scrolled the alternate screen")
	}
	output(tm, "\x1b[?1049l")
	tm.Key(ck("pgup"))
	if !tm.tab().scr.Scrolled() {
		t.Fatal("the scrollback is back after the program ends")
	}
}

func TestScrollbackSurvivesAResize(t *testing.T) {
	tm := attachedTerminal(t, 30, 6)
	output(tm, lines(50))
	n := tm.tab().scr.ScrollbackLen()
	tm.Update(dialogs.Resized{Cols: 20, Rows: 12})
	if got := tm.tab().scr.ScrollbackLen(); got != n {
		t.Fatalf("scrollback %d, was %d", got, n)
	}
	tm.Key(ck("pgup"))
	tm.Render(20, 12)
	if got := tm.tab().scr.ScrollIndicator(); !strings.HasPrefix(got, "scrollback ") {
		t.Fatalf("%q", got)
	}
}
