package panels

// Unit tests of the terminal panel tab row (Requirement 21.25, task 22.32) for
// the parts the implementation tests leave open: the active tab in the
// `primary` token of the Bellu theme, wrapping with the left and right keys
// and leaving the tab row with the down key.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

func belluProfile(t *testing.T) (theme.Profile, func(theme.Token) string) {
	t.Helper()
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	sgr := func(tok theme.Token) string {
		c, err := th.Color(theme.Dark, tok)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("38;2;%d;%d;%dm", c.R, c.G, c.B)
	}
	return theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}, sgr
}

// tabRowLine returns the rendered row that holds the tab names.
func tabRowLine(t *testing.T, tm *Terminal) string {
	t.Helper()
	for _, l := range tm.Render(70, 12) {
		if strings.Contains(l, "Terminals") && strings.Contains(l, "Subagents") {
			return l
		}
	}
	t.Fatalf("no tab row in\n%s", strings.Join(tm.Render(70, 12), "\n"))
	return ""
}

// activeTab returns the tab name drawn right after the primary color.
func activeTab(t *testing.T, line, primary string) string {
	t.Helper()
	for _, name := range topNames {
		if strings.Contains(line, primary+name) {
			return name
		}
	}
	return ""
}

func TestTabRowMarksTheActiveTabWithPrimary(t *testing.T) {
	prof, sgr := belluProfile(t)
	tm := jobsTerminal(t)
	tm.SetProfile(prof)
	line := tabRowLine(t, tm)
	if got := activeTab(t, line, sgr("primary")); got != "Terminals" {
		t.Fatalf("active tab %q in %q", got, line)
	}
	if strings.Count(line, sgr("primary")) != 1 {
		t.Fatalf("more than one tab in primary: %q", line)
	}
	if strings.Contains(line, "[Terminals]") {
		t.Fatalf("color profile draws the bracket mark of no color: %q", line)
	}
}

func TestTabRowLeftAndRightWrap(t *testing.T) {
	prof, sgr := belluProfile(t)
	tm := jobsTerminal(t)
	tm.SetProfile(prof)
	tm.Key(act(keys.ActTerminalTabs))
	steps := []struct {
		key, want string
	}{
		{"left", "Subagents"}, // wraps from the first tab to the last
		{"right", "Terminals"},
		{"right", "Shells"},
		{"right", "Subagents"},
		{"right", "Terminals"}, // wraps from the last tab to the first
	}
	for i, s := range steps {
		tm.Key(ck(s.key))
		tm.Drain()
		if got := activeTab(t, tabRowLine(t, tm), sgr("primary")); got != s.want {
			t.Fatalf("step %d (%s): active %q, want %q", i, s.key, got, s.want)
		}
	}
}

func TestTabRowDownGivesTheFocusBack(t *testing.T) {
	tm := jobsTerminal(t)
	tm.Key(act(keys.ActTerminalTabs))
	tm.Key(ck("right"))
	tm.Drain()
	tm.Key(ck("down"))
	if tm.tabFocus {
		t.Fatal("down kept the focus on the tab row")
	}
	// With the focus on the list, left and right no longer switch tabs.
	tm.Key(ck("right"))
	tm.Drain()
	if tm.top != topShells {
		t.Fatalf("a key on the list switched the tab to %d", tm.top)
	}
}
