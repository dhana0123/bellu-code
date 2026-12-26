package app

import (
	"context"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// dkRec counts everything that reaches the recording view, dialog and runner.
type dkRec struct {
	viewKeys, viewActions, viewMouse int
	dlgKeys, dlgMouse                int
	effects                          int
	lastCancel                       bool
}

func (r *dkRec) Run(_ context.Context, _ store.Effect) []any { r.effects++; return nil }

type dkView struct{ r *dkRec }

func (v dkView) Render(_ Env, w, h int) []string { return make([]string, h) }
func (v dkView) Key(Env, dialogs.Key) Outcome    { v.r.viewKeys++; return Outcome{} }
func (v dkView) Action(Env, keys.Action) (Outcome, bool) {
	v.r.viewActions++
	return Outcome{}, true
}
func (v dkView) Mouse(Env, dialogs.Mouse) Outcome { v.r.viewMouse++; return Outcome{} }

type dkDialog struct{ r *dkRec }

func (d dkDialog) Key(k dialogs.Key) dialogs.Result {
	d.r.dlgKeys++
	d.r.lastCancel = k.Cancel()
	return dialogs.Result{Done: d.r.lastCancel}
}
func (d dkDialog) Mouse(dialogs.Mouse) dialogs.Result { d.r.dlgMouse++; return dialogs.Result{} }
func (d dkDialog) Render(_, h int) []string           { return make([]string, h) }

func dkHeadless(r *dkRec, mouse bool, route store.Route) *Headless {
	reg := NewRegistry()
	reg.Route(store.RouteHome, dkView{r})
	reg.Route(store.RouteSession, dkView{r})
	reg.Dialog(DialogPalette, func(Env, store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dkDialog{r}}
	})
	p := prefs.Default()
	p.Mouse = mouse
	h := NewHeadless(Options{
		Registry: reg,
		Runner:   r,
		Prefs:    p,
		Start:    []any{store.Navigate{Route: route}},
	}, 100, 30)
	*r = dkRec{}
	return h
}

var dkKeys = []tea.KeyPressMsg{
	{Code: 'x', Mod: tea.ModCtrl}, {Code: 'p', Mod: tea.ModCtrl}, {Code: 'n', Mod: tea.ModCtrl},
	{Code: 'l', Mod: tea.ModCtrl}, {Code: 't', Mod: tea.ModCtrl}, {Code: 'd', Mod: tea.ModCtrl},
	{Code: 'c', Mod: tea.ModCtrl}, {Code: 'x', Mod: tea.ModAlt}, {Code: 'h', Mod: tea.ModAlt},
	{Code: tea.KeyTab}, {Code: tea.KeyTab, Mod: tea.ModShift}, {Code: tea.KeyEnter},
	{Code: tea.KeyUp}, {Code: tea.KeyDown}, {Code: tea.KeyPgUp}, {Code: tea.KeyPgDown},
	{Code: tea.KeyHome}, {Code: tea.KeyEnd}, {Code: tea.KeyBackspace},
	{Code: 'a', Text: "a"}, {Code: 'z', Text: "z"}, {Code: '?', Text: "?"}, {Code: '/', Text: "/"},
	{Code: ' ', Text: " "}, {Code: 'j', Text: "j"}, {Code: 'k', Text: "k"},
	{Code: tea.KeyEscape},
}

func dkRoute(rt *rapid.T) store.Route {
	if rapid.Bool().Draw(rt, "session") {
		return store.Route{Kind: store.RouteSession, SessionID: "s1"}
	}
	return store.Route{Kind: store.RouteHome}
}

func dkSnap(h *Headless) store.State {
	s := h.State()
	s.Dialogs = nil
	return s
}

// Feature: bellu-code-tui, Property 38: Dialogs capture keys and disabled mouse is ignored
// **Validates: Requirements 12.7, 12.11**
func TestDkPropDialogCapturesKeys(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		r := &dkRec{}
		h := dkHeadless(r, rapid.Bool().Draw(rt, "mouse"), dkRoute(rt))
		open := store.DialogOpened{Dialog: store.DialogState{Kind: DialogPalette}}
		h.Send(open)
		if len(h.State().Dialogs) != 1 {
			rt.Fatalf("dialog did not open")
		}
		*r = dkRec{}
		before := dkSnap(h)
		seq := rapid.SliceOfN(rapid.SampledFrom(dkKeys), 1, 40).Draw(rt, "keys")
		sent := 0
		for i, k := range seq {
			h.Send(k)
			sent++
			if r.viewKeys != 0 || r.viewActions != 0 || r.effects != 0 {
				rt.Fatalf("key %d (%s) leaked: viewKeys=%d viewActions=%d effects=%d",
					i, k.String(), r.viewKeys, r.viewActions, r.effects)
			}
			if r.dlgKeys != sent {
				rt.Fatalf("dialog got %d of %d keys", r.dlgKeys, sent)
			}
			if got := dkSnap(h); !reflect.DeepEqual(got, before) {
				rt.Fatalf("state changed after key %d (%s)", i, k.String())
			}
			closed := len(h.State().Dialogs) == 0
			if closed != r.lastCancel {
				rt.Fatalf("dialog closed=%v but last key cancel=%v (%s)", closed, r.lastCancel, k.String())
			}
			if k.Code == tea.KeyEscape && !closed {
				rt.Fatalf("esc did not close the dialog")
			}
			if closed {
				h.Send(open)
				r.lastCancel = false
			}
		}
	})
}

// Feature: bellu-code-tui, Property 38: Dialogs capture keys and disabled mouse is ignored
// **Validates: Requirements 12.7, 12.11**
func TestDkPropDisabledMouseIgnored(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		r := &dkRec{}
		h := dkHeadless(r, false, dkRoute(rt))
		if rapid.Bool().Draw(rt, "dialog") {
			h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: DialogPalette}})
		}
		*r = dkRec{}
		before := h.State()
		frame := h.View()
		coord := rapid.IntRange(-5, 120)
		msgs := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) tea.Msg {
			x, y := coord.Draw(t, "x"), coord.Draw(t, "y")
			switch rapid.IntRange(0, 4).Draw(t, "kind") {
			case 0:
				return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
			case 1:
				return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}
			case 2:
				return tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp}
			case 3:
				return tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}
			}
			return tea.MouseMotionMsg{X: x, Y: y}
		}), 1, 40).Draw(rt, "mouse")
		for _, m := range msgs {
			h.Send(m)
		}
		if r.viewMouse != 0 || r.dlgMouse != 0 || r.effects != 0 {
			rt.Fatalf("mouse leaked: view=%d dialog=%d effects=%d", r.viewMouse, r.dlgMouse, r.effects)
		}
		if !reflect.DeepEqual(h.State(), before) {
			rt.Fatalf("state changed by disabled mouse")
		}
		if h.View() != frame {
			rt.Fatalf("frame changed by disabled mouse")
		}

		// The keyboard still works.
		plain := tea.KeyPressMsg{Code: 'z', Text: "z"}
		h.Send(plain)
		if len(before.Dialogs) > 0 {
			if r.dlgKeys != 1 {
				rt.Fatalf("keyboard did not reach the dialog")
			}
			h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
			if len(h.State().Dialogs) != 0 {
				rt.Fatalf("esc did not close the dialog after mouse input")
			}
		} else if r.viewKeys != 1 {
			rt.Fatalf("keyboard did not reach the view: viewKeys=%d", r.viewKeys)
		}
	})
}
