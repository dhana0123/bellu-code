package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

func fixedStrip(label string, n int) Strip {
	return Strip{
		Size: func(Env, int, int) int { return n },
		Render: func(_ Env, w, h int) []string {
			rows := make([]string, h)
			for i := range rows {
				rows[i] = label
			}
			return rows
		},
	}
}

func TestNoSlotsKeepsFrame(t *testing.T) {
	resetExtRegistries(t)
	h, _ := newHome(t, Options{})
	before := screen(h, 80, 24)
	AddStrip(StripTop, "t", 0, Strip{Size: func(Env, int, int) int { return 0 }, Render: func(Env, int, int) []string { return nil }})
	h.Send(sizeMsg(80, 24))
	if after := screen(h, 80, 24); after != before {
		t.Fatalf("a hidden strip changed the frame:\n%s\n---\n%s", before, after)
	}
}

func TestStripsPlaceAroundRoute(t *testing.T) {
	resetExtRegistries(t)
	AddStrip(StripBottom, "bot", 0, fixedStrip("BOTTOM", 1))
	AddStrip(StripTop, "top", 0, fixedStrip("TOP", 1))
	AddStrip(StripSide, "side", 0, fixedStrip("S|", 2))
	h, _ := newHome(t, Options{})
	rows := strings.Split(screen(h, 80, 24), "\n")
	if !strings.HasPrefix(rows[0], "TOP") || !strings.HasPrefix(rows[22], "BOTTOM") {
		t.Fatalf("top or bottom missing:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.HasPrefix(rows[1], "S|") || !strings.Contains(rows[1], "recorder") {
		t.Fatalf("side strip or route wrong: %q", rows[1])
	}
	expectPanic(t, "dup", func() { AddStrip(StripTop, "top", 0, fixedStrip("x", 1)) })
	expectPanic(t, "nil", func() { AddStrip(StripTop, "n", 0, Strip{}) })
}

func TestMouseInsetAndHitRegion(t *testing.T) {
	resetExtRegistries(t)
	AddStrip(StripTop, "top", 0, fixedStrip("TOP", 2))
	h, rec := newHome(t, Options{})
	m := h.Model()
	lay := m.layout()
	ev := dialogs.Mouse{X: 3, Y: 5}
	if !m.insetMouse(lay, &ev) || ev.Y != 3 || ev.X != 3 {
		t.Fatalf("inset wrong: %+v", ev)
	}
	ev = dialogs.Mouse{X: 3, Y: 1}
	if m.insetMouse(lay, &ev) {
		t.Fatal("click on a strip must not reach the route")
	}
	var seen dialogs.Mouse
	AddHitRegion("hit", 0, func(_ *Model, _ Env, _ Layout, e dialogs.Mouse) (Outcome, bool) {
		seen = e
		return Outcome{}, e.X == 0
	})
	h.Send(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if seen.X != 0 || len(rec.mice) != 0 {
		t.Fatalf("region did not claim the click: %+v %v", seen, rec.mice)
	}
	h.Send(tea.MouseClickMsg{X: 4, Y: 6, Button: tea.MouseLeft})
	if len(rec.mice) != 1 || rec.mice[0].Y != 4 {
		t.Fatalf("route did not get the inset click: %+v", rec.mice)
	}
	expectPanic(t, "dup", func() {
		AddHitRegion("hit", 0, func(*Model, Env, Layout, dialogs.Mouse) (Outcome, bool) { return Outcome{}, false })
	})
}

func TestOverlayDrawsOverBody(t *testing.T) {
	resetExtRegistries(t)
	AddOverlay("o", 0, func(_ Env, _ Layout, rows []string) { rows[2] = padTo("OVER", 80) })
	h, _ := newHome(t, Options{})
	if s := screen(h, 80, 24); !strings.Contains(strings.Split(s, "\n")[2], "OVER") {
		t.Fatalf("overlay missing:\n%s", s)
	}
	expectPanic(t, "dup", func() { AddOverlay("o", 0, func(Env, Layout, []string) {}) })
}

type fullView struct {
	recorder
	full bool
}

func (v *fullView) FullBody(Env) bool { return v.full }

func TestFullBodyViewTakesTheFooterRow(t *testing.T) {
	reg := NewRegistry()
	fv := &fullView{}
	reg.Route(store.RouteHome, fv)
	h := NewHeadless(Options{Registry: reg, Prefs: prefs.Default()}, 80, 24)
	if lay := h.Model().layout(); lay.Body.H != 23 || lay.Footer.H != 1 {
		t.Fatalf("normal layout %+v", lay)
	}
	if got := len(strings.Split(h.Model().render(), "\n")); got != 24 {
		t.Fatalf("%d rows", got)
	}
	fv.full = true
	lay := h.Model().layout()
	if lay.Body.H != 24 || lay.Footer.H != 0 {
		t.Fatalf("full body layout %+v", lay)
	}
	if got := len(strings.Split(h.Model().render(), "\n")); got != 24 {
		t.Fatalf("full body frame has %d rows", got)
	}
}
