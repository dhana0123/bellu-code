package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// With the Timeline focused the plain arrows scroll it, while ctrl+up and
// ctrl+down go on to their own actions (the sidebar session keys).
func TestTimelineFocusLeavesModifiedArrows(t *testing.T) {
	m := New(Options{})
	m.mx.focus, m.mx.focusSet = PaneTimeline, true
	if _, took := focusKeys(m, Env{}, tea.KeyPressMsg{Code: tea.KeyUp}); !took {
		t.Fatal("up does not scroll the focused Timeline")
	}
	for _, mod := range []tea.KeyMod{tea.ModCtrl, tea.ModAlt, tea.ModShift} {
		for _, code := range []rune{tea.KeyUp, tea.KeyDown} {
			if _, took := focusKeys(m, Env{}, tea.KeyPressMsg{Code: code, Mod: mod}); took {
				t.Fatalf("mod %v code %v was taken by the Timeline focus", mod, code)
			}
		}
	}
}
