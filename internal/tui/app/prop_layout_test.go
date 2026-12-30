package app_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func lyInside(r, outer app.Rect) bool {
	return r.W >= 0 && r.H >= 0 && r.X >= outer.X && r.Y >= outer.Y &&
		r.X+r.W <= outer.X+outer.W && r.Y+r.H <= outer.Y+outer.H
}

// lyHeadless opens a session view with the sidebar toggle on.
func lyHeadless(w, h int) *app.Headless {
	files := statefiles.NewMemory()
	files.SetSidebarVisible(true)
	reg := app.NewRegistry()
	session.Register(reg, session.Deps{Files: files, Profile: theme.Profile{NoColor: true}})
	hl := app.NewHeadless(app.Options{Registry: reg, Prefs: prefs.Default()}, w, h)
	hl.SendAll(
		store.SessionCreated{Data: wire.SessionData{Session: wire.SessionInfo{ID: "s1", Title: "Work", ProjectID: "p1", Agent: "build", Directory: "/home/u/proj"}}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}},
	)
	return hl
}

type lySnap struct {
	text   string
	cursor int
	scroll store.ScrollState
	route  store.Route
}

func lyTake(h *app.Headless) lySnap {
	s := lySnap{text: h.Model().Composer().Text(), cursor: h.Model().Composer().Cursor(), route: h.State().Route}
	if ss := h.State().Sessions["s1"]; ss != nil {
		s.scroll = ss.Scroll
	}
	return s
}

func lyResize(h *app.Headless, w, ht int) { h.Send(tea.WindowSizeMsg{Width: w, Height: ht}) }

func lyStrip(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' {
			return -1
		}
		return r
	}, s)
}

// Feature: bellu-code-tui, Property 44: Layout is a pure function of size, with a size gate
// Validates: Requirements 14.2, 14.7, 14.9, 14.10, 10.3
func TestPropLayoutAndSizeGate(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		sizeGen := func(name string) (int, int) {
			return rapid.IntRange(1, 300).Draw(rt, name+"W"), rapid.IntRange(1, 120).Draw(rt, name+"H")
		}

		// Pure layout, bounds and non-overlap.
		w, h := sizeGen("layout")
		dialog := rapid.Bool().Draw(rt, "dialog")
		toasts := rapid.IntRange(0, 8).Draw(rt, "toasts")
		a, b := app.ComputeLayout(w, h, dialog, toasts), app.ComputeLayout(w, h, dialog, toasts)
		if a != b {
			rt.Fatalf("ComputeLayout not pure at %dx%d: %+v vs %+v", w, h, a, b)
		}
		if term.SizeOK(w, h) {
			screen := app.Rect{W: w, H: h}
			for name, r := range map[string]app.Rect{"body": a.Body, "footer": a.Footer, "dialog": a.Dialog, "toasts": a.Toasts} {
				if r != (app.Rect{}) && !lyInside(r, screen) {
					rt.Fatalf("%s %+v outside %dx%d", name, r, w, h)
				}
			}
			if a.Body.Y+a.Body.H > a.Footer.Y {
				rt.Fatalf("body %+v overlaps footer %+v", a.Body, a.Footer)
			}
			if a.Footer.H < 1 || a.Body.H < 1 {
				rt.Fatalf("composer area lost: %+v", a)
			}
			if dialog && a.Dialog != (app.Rect{}) && !lyInside(a.Dialog, a.Body) {
				rt.Fatalf("dialog %+v outside body %+v", a.Dialog, a.Body)
			}
			if a.Toasts != (app.Rect{}) && !lyInside(a.Toasts, a.Body) {
				rt.Fatalf("toasts %+v outside body %+v", a.Toasts, a.Body)
			}
		}

		// Resize sequence on a live model.
		sw, sh := rapid.IntRange(60, 300).Draw(rt, "startW"), rapid.IntRange(16, 120).Draw(rt, "startH")
		h0 := lyHeadless(sw, sh)
		h0.Model().Composer().SetText(rapid.StringMatching(`[a-z ]{0,30}`).Draw(rt, "text"))
		lyResize(h0, sw, sh) // redraw: SetText bypasses the dirty mark
		before := lyTake(h0)
		viewBefore := h0.View()

		n := rapid.IntRange(1, 8).Draw(rt, "steps")
		for i := 0; i < n; i++ {
			rw, rh := sizeGen(fmt.Sprintf("step%d", i))
			lyResize(h0, rw, rh)
			if got := lyTake(h0); got != before {
				rt.Fatalf("state changed at %dx%d: %+v -> %+v", rw, rh, before, got)
			}
			view := h0.View()
			for _, l := range strings.Split(view, "\n") {
				if render.Width(l) > rw {
					rt.Fatalf("line wider than %d at %dx%d: %q", rw, rw, rh, l)
				}
			}
			if strings.Count(view, "\n")+1 > rh {
				rt.Fatalf("view taller than %d at %dx%d", rh, rw, rh)
			}
			if !term.SizeOK(rw, rh) {
				if !strings.HasPrefix(lyStrip(term.SizeWarning(rw, rh)), lyStrip(view)) || lyStrip(view) == "" {
					rt.Fatalf("size %dx%d should show only the warning, got %q", rw, rh, view)
				}
			} else {
				// Sidebar docked exactly from 121 columns (the tab strip may
				// take the first line).
				docked := false
				for _, l := range strings.Split(view, "\n") {
					docked = docked || strings.HasPrefix(lySGR.ReplaceAllString(lyStrip(l), ""), "⊕Newsession")
				}
				if docked != (rw >= session.SidebarMinCols) {
					rt.Fatalf("sidebar docked=%v at width %d:\n%s", docked, rw, lyStrip(view))
				}
			}
		}

		// Returning to the starting size restores the previous view.
		lyResize(h0, sw, sh)
		if got := h0.View(); got != viewBefore {
			rt.Fatalf("view not restored at %dx%d:\n%s\n---\n%s", sw, sh, viewBefore, got)
		}
		if got := lyTake(h0); got != before {
			rt.Fatalf("state not restored: %+v vs %+v", before, got)
		}
	})
}

var lySGR = regexp.MustCompile(`\x1b\[[0-9;]*m`)
