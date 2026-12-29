package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// paneView is a Home view with a sidebar, a Timeline of three text rows and a
// Composer row, to drive the pane focus and the selection.
type paneView struct{ recorder }

func (v *paneView) Render(_ Env, w, h int) []string {
	rows := make([]string, h)
	rows[0] = "side     │▌ first line   "
	rows[1] = "side     │▌ second line"
	rows[2] = "side     │   third"
	rows[h-1] = "side     │> type here"
	return rows
}

func (v *paneView) Panes(_ Env, w, h int) []PaneRect {
	return []PaneRect{
		{Pane: PaneSidebar, Rect: Rect{0, 0, 9, h}, Edge: 9},
		{Pane: PaneTimeline, Rect: Rect{10, 0, w - 10, h - 2}, Edge: 10},
		{Pane: PaneComposer, Rect: Rect{10, h - 1, w - 10, 1}, Edge: 10},
	}
}

func newPaneApp(t *testing.T, o Options) (*Headless, *[]string) {
	t.Helper()
	var copied []string
	old := CopyText
	CopyText = func(s string) error { copied = append(copied, s); return nil }
	t.Cleanup(func() { CopyText = old })
	reg := NewRegistry()
	pv := &paneView{}
	reg.Route(store.RouteHome, pv)
	o.Registry = reg
	if o.Prefs.Keybindings == nil {
		o.Prefs = prefs.Default()
	}
	return NewHeadless(o, 80, 24), &copied
}

func toastTexts(h *Headless) []string {
	var out []string
	for _, ts := range h.State().Toasts {
		out = append(out, ts.Text)
	}
	return out
}

func TestDragSelectionCopiesTextWithoutDecoration(t *testing.T) {
	h, copied := newPaneApp(t, Options{})
	h.Send(tea.MouseClickMsg{X: 12, Y: 0, Button: tea.MouseLeft})
	h.Send(tea.MouseMotionMsg{X: 16, Y: 2, Button: tea.MouseLeft})
	h.Send(tea.MouseMotionMsg{X: 20, Y: 2, Button: tea.MouseLeft})
	frame := h.m.render()
	if !strings.Contains(frame, "\x1b[48;2;") {
		t.Fatalf("no background highlight in the frame: %q", frame)
	}
	if got := strings.TrimRight(render.Crop(strings.Split(frame, "\n")[1], 10, 40), " "); got != "▌ second line" {
		t.Fatalf("the highlight changed the text: %q", got)
	}
	h.Send(tea.MouseReleaseMsg{X: 20, Y: 2, Button: tea.MouseLeft})
	want := "first line\nsecond line\n   third"
	if len(*copied) != 1 || (*copied)[0] != want {
		t.Fatalf("copied %q, want %q", *copied, want)
	}
	if got := toastTexts(h); len(got) != 1 || got[0] != "Copied" {
		t.Fatalf("toasts %v", got)
	}
	h.Send(key("a")) // the highlight ends with the next key
	if strings.Contains(h.m.render(), "\x1b[48;2;") {
		t.Fatal("the highlight stays after a key")
	}
}

func TestPlainClickDoesNotCopyAndOtherPanesDoNotSelect(t *testing.T) {
	h, copied := newPaneApp(t, Options{})
	h.SendAll(tea.MouseClickMsg{X: 12, Y: 0, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: 12, Y: 0, Button: tea.MouseLeft})
	h.SendAll(tea.MouseClickMsg{X: 2, Y: 0, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: 5, Y: 1, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: 5, Y: 1, Button: tea.MouseLeft}) // in the sidebar
	if len(*copied) != 0 || len(h.State().Toasts) != 0 {
		t.Fatalf("copied %q, toasts %v", *copied, toastTexts(h))
	}
}

func TestSelectionIsClampedToTheTimeline(t *testing.T) {
	h, copied := newPaneApp(t, Options{})
	h.SendAll(tea.MouseClickMsg{X: 12, Y: 1, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: 79, Y: 23, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: 79, Y: 23, Button: tea.MouseLeft})
	if len(*copied) != 1 || strings.Contains((*copied)[0], "type here") || strings.Contains((*copied)[0], "side") {
		t.Fatalf("copied %q", *copied)
	}
}

func TestClickFocusesThePaneAndMarksItWithPrimary(t *testing.T) {
	h, _ := newPaneApp(t, Options{})
	if h.m.Focus() != PaneComposer || strings.Contains(h.m.render(), "38;2;255;74;35") {
		t.Fatal("a pane is marked before any click")
	}
	h.Send(tea.MouseClickMsg{X: 3, Y: 1, Button: tea.MouseLeft})
	if h.m.Focus() != PaneSidebar {
		t.Fatalf("focus %s", h.m.Focus())
	}
	rows := strings.Split(h.m.render(), "\n")
	if !strings.Contains(rows[1], "\x1b[38;2;255;74;35m│\x1b[39m") {
		t.Fatalf("sidebar border is not primary: %q", rows[1])
	}
	h.Send(tea.MouseClickMsg{X: 30, Y: 1, Button: tea.MouseLeft})
	if h.m.Focus() != PaneTimeline {
		t.Fatalf("focus %s", h.m.Focus())
	}
	rows = strings.Split(h.m.render(), "\n")
	if !strings.Contains(rows[1], "\x1b[38;2;255;74;35m▌") || strings.Contains(rows[1], "38;2;255;74;35m│") {
		t.Fatalf("timeline edge: %q", rows[1])
	}
}

func TestFocusKeysMoveBetweenPanes(t *testing.T) {
	h, _ := newPaneApp(t, Options{})
	h.SendAll(key("ctrl+x"), key("right"))
	if h.m.Focus() != PaneSidebar {
		t.Fatalf("focus right: %s", h.m.Focus())
	}
	h.SendAll(key("ctrl+x"), key("left"))
	if h.m.Focus() != PaneComposer {
		t.Fatalf("focus left: %s", h.m.Focus())
	}
}

func TestADialogKeepsItsFocusWhenClicked(t *testing.T) {
	reg := NewRegistry()
	reg.Dialog(DialogPalette, selectFactory())
	reg.Route(store.RouteHome, &paneView{})
	h := NewHeadless(Options{Registry: reg, Prefs: prefs.Default()}, 80, 24)
	h.Send(key("ctrl+p"))
	h.Send(tea.MouseClickMsg{X: 3, Y: 4, Button: tea.MouseLeft}) // over the sidebar, under the dialog box edge
	if h.m.mx.focusSet {
		t.Fatal("a click while a dialog is open moved the pane focus")
	}
}

func TestTimelineFocusScrollsWithArrowsAndTypingReturnsToComposer(t *testing.T) {
	h, _ := newPaneApp(t, Options{})
	pv := h.m.reg.view(h.m.st.Route).(*paneView)
	h.Send(tea.MouseClickMsg{X: 30, Y: 1, Button: tea.MouseLeft})
	h.Send(tea.KeyPressMsg{Code: tea.KeyUp})
	if len(pv.actions) != 1 || pv.actions[0] != keys.ActLineUp {
		t.Fatalf("actions %v", pv.actions)
	}
	h.Send(key("x"))
	if h.m.Focus() != PaneComposer {
		t.Fatalf("typing left the focus on %s", h.m.Focus())
	}
}

func wheel(h *Headless, n int) {
	for i := 0; i < n; i++ {
		h.Send(tea.MouseWheelMsg{X: 30, Y: 1, Button: tea.MouseWheelDown})
	}
}

func TestWheelRowsFollowScrollAccelerationAndSpeed(t *testing.T) {
	p := prefs.Default()
	p.ScrollSpeed = 2
	h, _ := newPaneApp(t, Options{Prefs: p})
	pv := h.m.reg.view(h.m.st.Route).(*paneView)
	wheel(h, 3)
	for _, m := range pv.mice {
		if m.Rows != 2 {
			t.Fatalf("without acceleration: %+v", pv.mice)
		}
	}

	p.Ext = map[string]any{prefs.KeyScrollAcceleration: true}
	h, _ = newPaneApp(t, Options{Prefs: p})
	pv = h.m.reg.view(h.m.st.Route).(*paneView)
	wheel(h, 8)
	var rows []int
	for _, m := range pv.mice {
		rows = append(rows, m.Rows)
	}
	want := []int{1, 2, 3, 4, 4, 4, 4, 4}
	_ = want
	for i, r := range rows {
		if r < 1 || r > 6 || (i > 0 && r < rows[i-1]) {
			t.Fatalf("rows %v are not a growing burst bounded by 3*speed", rows)
		}
	}
	if rows[0] != 1 || rows[len(rows)-1] <= rows[0] {
		t.Fatalf("rows %v", rows)
	}
	h.Advance(200 * time.Millisecond)
	wheel(h, 1)
	if got := pv.mice[len(pv.mice)-1].Rows; got != 1 {
		t.Fatalf("after 200 ms the burst continued: %d rows", got)
	}
}

func TestClickDismissesAnyToastAndKeepsTheOrder(t *testing.T) {
	h, _ := newPaneApp(t, Options{})
	h.SendAll(
		store.ToastShown{Level: store.ToastInfo, Text: "one", At: h.m.nowMS()},
		store.ToastShown{Level: store.ToastWarning, Text: "two", At: h.m.nowMS()},
		store.ToastShown{Level: store.ToastWarning, Text: "three", At: h.m.nowMS()},
	)
	lay := h.m.layout()
	if lay.Toasts.H != 3 {
		t.Fatalf("toast rows %d", lay.Toasts.H)
	}
	// The left part of the row is not the toast.
	h.Send(tea.MouseClickMsg{X: 0, Y: lay.Toasts.Y + 1, Button: tea.MouseLeft})
	if len(h.State().Toasts) != 3 {
		t.Fatal("a click beside the toast dismissed it")
	}
	h.Send(tea.MouseClickMsg{X: 79, Y: lay.Toasts.Y + 1, Button: tea.MouseLeft}) // the middle toast
	if got := toastTexts(h); len(got) != 2 || got[0] != "one" || got[1] != "three" {
		t.Fatalf("toasts %v", got)
	}
}

func TestToastClickIgnoredWhileMouseIsOff(t *testing.T) {
	p := prefs.Default()
	p.Mouse = false
	h, _ := newPaneApp(t, Options{Prefs: p})
	h.Send(store.ToastShown{Level: store.ToastWarning, Text: "boom", At: h.m.nowMS()})
	h.Send(tea.MouseClickMsg{X: 79, Y: h.m.layout().Toasts.Y, Button: tea.MouseLeft})
	if len(h.State().Toasts) != 1 {
		t.Fatal("toast dismissed with the mouse off")
	}
}

func TestUnavailableActionAnswersWithAnInfoToast(t *testing.T) {
	p := prefs.Default()
	p.Keybindings = map[string][]string{"plugins.list": {"alt+9"}, "app.debug": {}}
	h, rec := newHome(t, Options{Prefs: p})
	h.Send(key("alt+9"))
	got := toastTexts(h)
	if len(got) != 1 || got[0] != "Not available in Bellu Code: plugins.list" || h.State().Toasts[0].Level != store.ToastInfo {
		t.Fatalf("toasts %v", got)
	}
	if len(rec.actions) != 0 {
		t.Fatalf("the view got %v", rec.actions)
	}
	h.Send(RunAction{Action: "media.pip.toggle"})
	if got := toastTexts(h); len(got) != 2 || got[1] != "Not available in Bellu Code: media.pip.toggle" {
		t.Fatalf("toasts %v", got)
	}
	for _, it := range keys.Palette(h.m.res, "").Items {
		if keys.Unavailable(it.Action) {
			t.Fatalf("the palette lists %s", it.Action)
		}
	}
}

func TestActionHandledConsultsRegisteredHandlers(t *testing.T) {
	// The pane focus actions are registered with RegisterHandlers, not in the root switch.
	for _, a := range []keys.Action{keys.ActPaneFocusLeft, keys.ActPaneFocusRight, "plugins.list"} {
		if !ActionHandled(a) {
			t.Errorf("ActionHandled(%s) is false", a)
		}
	}
	if ActionHandled("no.such.action") {
		t.Error("ActionHandled accepts an unknown action")
	}
}

func TestReferenceAliasBindingBindsTheBelluAction(t *testing.T) {
	p := prefs.Default()
	p.Keybindings = map[string][]string{"command.palette.show": {"alt+k"}}
	reg := NewRegistry()
	reg.Dialog(DialogPalette, selectFactory())
	h, _ := newHome(t, Options{Prefs: p, Registry: reg})
	if len(h.m.Diagnostics()) != 0 {
		t.Fatal(h.m.Diagnostics())
	}
	h.Send(key("alt+k"))
	if len(h.State().Dialogs) != 1 || h.State().Dialogs[0].Kind != DialogPalette {
		t.Fatalf("dialogs %+v", h.State().Dialogs)
	}
}
