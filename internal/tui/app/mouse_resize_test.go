package app

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 86: Sidebar width stays in bounds and resets
// **Validates: Requirements 22.47, 22.48, 22.49**
func TestPaneDragPropWidthStaysInBoundsAndResets(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		total := rapid.IntRange(121, 400).Draw(t, "total")
		ox := rapid.IntRange(0, 3).Draw(t, "ox")
		lo, hi := prefs.SidebarBounds(total)
		if lo != 24 || hi != min(60, total-44) {
			t.Fatalf("bounds [%d,%d] at %d columns, want [24,%d]", lo, hi, total, min(60, total-44))
		}
		if prefs.SidebarDoublePress != 300*time.Millisecond || prefs.SidebarDefaultWidth != 42 {
			t.Fatalf("double press %v, default width %d", prefs.SidebarDoublePress, prefs.SidebarDefaultWidth)
		}
		d := paneDrag{}
		now := time.Unix(1000, 0)
		for i := 0; i < rapid.IntRange(1, 40).Draw(t, "n"); i++ {
			switch rapid.IntRange(0, 2).Draw(t, "ev") {
			case 0:
				w := prefs.ClampSidebar(max(d.width, 1), total)
				x := ox + w + rapid.IntRange(-1, 0).Draw(t, "dx")
				now = now.Add(time.Duration(rapid.IntRange(1, 600).Draw(t, "dt")) * time.Millisecond)
				gap := now.Sub(d.lastPress)
				wantReset := d.lastSet && gap <= prefs.SidebarDoublePress
				if got := d.press(x, ox+w, now); got != wantReset {
					t.Fatalf("reset = %v, want %v (gap %v)", got, wantReset, gap)
				}
				if wantReset && d.width != prefs.SidebarDefaultWidth {
					t.Fatalf("reset width = %d", d.width)
				}
			case 1:
				x := rapid.IntRange(-20, total+50).Draw(t, "x")
				d.motion(x, ox, total)
				if d.dragging && (d.width < lo || d.width > hi) {
					t.Fatalf("width %d outside [%d,%d]", d.width, lo, hi)
				}
			case 2:
				moved := d.moved
				if commit := d.release(); commit != moved {
					t.Fatalf("commit = %v, moved = %v", commit, moved)
				}
			}
		}
	})
}

func TestPaneDragWithoutMotionLeavesWidthUnchanged(t *testing.T) {
	d := paneDrag{width: 40}
	now := time.Unix(1000, 0)
	d.press(40, 40, now)
	d.motion(40, 0, 120) // same column as the press
	if d.width != 40 {
		t.Fatalf("width = %d, want 40", d.width)
	}
	if d.release() {
		t.Fatal("a drag that never moved must not save")
	}
}

func TestPaneDragFollowsPointerWithGrabOffset(t *testing.T) {
	d := paneDrag{width: 32}
	d.press(31, 32, time.Unix(1, 0)) // pressed one cell left of the edge
	d.motion(40, 0, 120)
	if d.width != 41 {
		t.Fatalf("width = %d, want 41 (pointer 40 + grab 1)", d.width)
	}
	d.motion(5, 0, 120)
	if d.width != prefs.SidebarMinWidth {
		t.Fatalf("width = %d, want clamp to %d", d.width, prefs.SidebarMinWidth)
	}
	d.motion(500, 0, 100)
	if d.width != 100-prefs.SidebarMainMin {
		t.Fatalf("width = %d, want %d", d.width, 100-prefs.SidebarMainMin)
	}
	d.motion(500, 0, 300)
	if d.width != prefs.SidebarMaxWidth {
		t.Fatalf("width = %d, want %d", d.width, prefs.SidebarMaxWidth)
	}
}

func TestSidebarWidthForReclampsWithoutWriting(t *testing.T) {
	st := statefiles.NewMemory()
	st.SaveLayout(statefiles.Layout{SidebarWidth: 60})
	SetLayoutStore(nil)
	SetLayoutStore(st)
	t.Cleanup(func() { SetLayoutStore(nil); SetSidebarWidth(0) })
	if got := SidebarWidthFor(200); got != 60 {
		t.Fatalf("width at 200 = %d, want 60", got)
	}
	if got := SidebarWidthFor(121); got != 60 {
		t.Fatalf("width at 121 = %d, want 60 (clamped)", got)
	}
	if got := SidebarWidthFor(120); got != 0 {
		t.Fatalf("overlay width = %d, want 0 (default)", got)
	}
	if got := st.LoadLayout().SidebarWidth; got != 60 {
		t.Fatalf("saved width = %d, the re-clamp must not write", got)
	}
}

// dragView is a session view with a docked sidebar whose width follows
// SidebarWidthFor, so the mouse test sees the handle where the view draws it.
type dragView struct{ recorder }

func (v *dragView) Render(_ Env, w, h int) []string {
	return make([]string, h)
}
func (v *dragView) Panes(_ Env, w, h int) []PaneRect {
	sb := SidebarWidthFor(w)
	if sb == 0 {
		sb = prefs.SidebarDefaultWidth
	}
	return []PaneRect{
		{Pane: PaneSidebar, Rect: Rect{0, 0, sb, h}, Edge: sb},
		{Pane: PaneComposer, Rect: Rect{sb + 1, h - 1, w - sb - 1, 1}, Edge: sb + 1},
	}
}

func newDragApp(t *testing.T, w, h int) (*Headless, *statefiles.Store) {
	t.Helper()
	files := statefiles.NewMemory()
	SetLayoutStore(nil)
	SetLayoutStore(files)
	t.Cleanup(func() { SetLayoutStore(nil); SetSidebarWidth(0) })
	reg := NewRegistry()
	v := &dragView{}
	reg.Route(store.RouteHome, &v.recorder)
	reg.Route(store.RouteSession, v)
	o := Options{Registry: reg, Runner: &Runner{API: newFakeCore(), Sleep: func(context.Context, time.Duration) error { return errors.New("toasts stay") }}, Prefs: prefs.Default()}
	o.Prefs.Mouse = true
	hl := NewHeadless(o, w, h)
	hl.SendAll(store.SessionsLoaded{Sessions: nil})
	hl.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	return hl, files
}

func TestPaneHandleDragSavesOnReleaseAndRedraws(t *testing.T) {
	hl, files := newDragApp(t, 130, 30)
	edge := SidebarWidthFor(130)
	if edge != 42 {
		t.Fatalf("start width = %d, want 42", edge)
	}
	hl.Send(tea.MouseClickMsg{X: edge, Y: 5, Button: tea.MouseLeft})
	if !SidebarDragging() || !SidebarHandleActive() {
		t.Fatal("a press on the handle must start a drag")
	}
	hl.Send(tea.MouseMotionMsg{X: 55, Y: 20, Button: tea.MouseLeft})
	hl.Send(tea.MouseMotionMsg{X: 50, Y: 2, Button: tea.MouseLeft}) // left the handle: still follows
	if got := SidebarWidthFor(130); got != 50 {
		t.Fatalf("width during the drag = %d, want 50", got)
	}
	if got := files.LoadLayout().SidebarWidth; got != 0 {
		t.Fatalf("saved before release = %d", got)
	}
	hl.Send(tea.MouseReleaseMsg{X: 50, Y: 2, Button: tea.MouseLeft})
	if SidebarDragging() {
		t.Fatal("the release must end the drag")
	}
	if got := files.LoadLayout().SidebarWidth; got != 50 {
		t.Fatalf("saved width = %d, want 50", got)
	}
}

func TestPaneHandleDoublePressResetsToDefault(t *testing.T) {
	hl, files := newDragApp(t, 130, 30)
	SetSidebarWidth(48)
	edge := SidebarWidthFor(130)
	press := func() {
		hl.Send(tea.MouseClickMsg{X: edge, Y: 5, Button: tea.MouseLeft})
		hl.Send(tea.MouseReleaseMsg{X: edge, Y: 5, Button: tea.MouseLeft})
	}
	press()
	press() // the headless clock moves by a frame per message, well under 300 ms
	if got := SidebarWidthFor(130); got != prefs.SidebarDefaultWidth {
		t.Fatalf("width = %d, want %d", got, prefs.SidebarDefaultWidth)
	}
	if got := files.LoadLayout().SidebarWidth; got != prefs.SidebarDefaultWidth {
		t.Fatalf("saved = %d, want the default", got)
	}
}

func TestPaneHandleIgnoredWhenNotDockedOrOffHandle(t *testing.T) {
	hl, _ := newDragApp(t, 100, 30) // below SidebarDockCols: overlay sidebar, no handle
	hl.Send(tea.MouseClickMsg{X: 42, Y: 5, Button: tea.MouseLeft})
	if SidebarDragging() {
		t.Fatal("no Pane_Handle below the docked width")
	}
	hl2, _ := newDragApp(t, 130, 30)
	hl2.Send(tea.MouseClickMsg{X: 10, Y: 5, Button: tea.MouseLeft})
	if SidebarDragging() {
		t.Fatal("a press inside the sidebar is not on the handle")
	}
	hl2.Send(tea.MouseMotionMsg{X: 42, Y: 5})
	if !SidebarHandleActive() {
		t.Fatal("the pointer over the handle must mark it")
	}
	hl2.Send(tea.MouseMotionMsg{X: 80, Y: 5})
	if SidebarHandleActive() {
		t.Fatal("the pointer left the handle")
	}
}
