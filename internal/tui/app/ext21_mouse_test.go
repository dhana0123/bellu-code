package app

// Unit tests of the mouse parts of Requirement 21 (task 22.33) that
// mouse_ext_test.go leaves open: with mouse support off a click moves no focus
// and a drag copies nothing (Requirement 4.11 with 21.92 and 21.93), a click on
// the Composer takes the focus back from another pane, and clicks dismiss the
// toasts one at a time while the others keep their order (Requirement 21.101).

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

const primarySGR = "38;2;255;74;35"

func TestMouseOffMovesNoFocusAndCopiesNothing(t *testing.T) {
	p := prefs.Default()
	p.Mouse = false
	h, copied := newPaneApp(t, Options{Prefs: p})
	h.Send(tea.MouseClickMsg{X: 3, Y: 1, Button: tea.MouseLeft})
	if h.m.Focus() != PaneComposer {
		t.Fatalf("a click with the mouse off moved the focus to %s", h.m.Focus())
	}
	h.SendAll(tea.MouseClickMsg{X: 12, Y: 0, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: 20, Y: 2, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: 20, Y: 2, Button: tea.MouseLeft})
	if len(*copied) != 0 || len(h.State().Toasts) != 0 {
		t.Fatalf("a drag with the mouse off copied %q (toasts %v)", *copied, toastTexts(h))
	}
	if strings.Contains(h.m.render(), "\x1b[48;2;") {
		t.Fatal("a drag with the mouse off drew a highlight")
	}
}

func TestClickingTheComposerTakesTheFocusBack(t *testing.T) {
	h, _ := newPaneApp(t, Options{})
	h.Send(tea.MouseClickMsg{X: 3, Y: 1, Button: tea.MouseLeft})
	if h.m.Focus() != PaneSidebar {
		t.Fatalf("focus %s", h.m.Focus())
	}
	var comp screenPane
	for _, sp := range h.m.screenPanes(h.m.layout()) {
		if sp.Pane == PaneComposer {
			comp = sp
		}
	}
	if comp.Rect.H == 0 {
		t.Fatal("no Composer pane")
	}
	h.Send(tea.MouseClickMsg{X: comp.Rect.X + 2, Y: comp.Rect.Y, Button: tea.MouseLeft})
	if h.m.Focus() != PaneComposer {
		t.Fatalf("a click on the Composer left the focus on %s", h.m.Focus())
	}
	rows := strings.Split(h.m.render(), "\n")
	if strings.Contains(rows[1], primarySGR+"m│") {
		t.Fatalf("the sidebar is still marked: %q", rows[1])
	}
}

func TestClicksDismissToastsOneAtATime(t *testing.T) {
	h, _ := newPaneApp(t, Options{})
	h.SendAll(
		store.ToastShown{Level: store.ToastInfo, Text: "one", At: h.m.nowMS()},
		store.ToastShown{Level: store.ToastError, Text: "two", At: h.m.nowMS()},
		store.ToastShown{Level: store.ToastWarning, Text: "three", At: h.m.nowMS()},
	)
	// The top toast first: the two below it keep their order.
	h.Send(tea.MouseClickMsg{X: 79, Y: h.m.layout().Toasts.Y, Button: tea.MouseLeft})
	if got := strings.Join(toastTexts(h), ","); got != "two,three" {
		t.Fatalf("after the first click: %s", got)
	}
	// Then the last one.
	lay := h.m.layout()
	h.Send(tea.MouseClickMsg{X: 79, Y: lay.Toasts.Y + lay.Toasts.H - 1, Button: tea.MouseLeft})
	if got := strings.Join(toastTexts(h), ","); got != "two" {
		t.Fatalf("after the second click: %s", got)
	}
	// The persistent error toast goes with a click too.
	h.Send(tea.MouseClickMsg{X: 79, Y: h.m.layout().Toasts.Y, Button: tea.MouseLeft})
	if len(h.State().Toasts) != 0 {
		t.Fatalf("toasts left: %v", toastTexts(h))
	}
}
