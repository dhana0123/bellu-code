package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// linkView is a Home view whose Timeline pane (columns 10 to 41) holds an
// address that wraps over two rows, a short address and a session identifier,
// drawn underlined as the Timeline draws a Link_Span.
type linkView struct{ recorder }

const ul, noUL = "\x1b[4m", "\x1b[24m"

func (v *linkView) Render(_ Env, w, h int) []string {
	rows := make([]string, h)
	pad := func(s string) string { return "side     │" + s }
	rows[0] = pad("see " + ul + "https://example.com/very/lo" + noUL)
	rows[1] = pad(ul + "ng/path?q=1" + noUL + " then")
	rows[2] = pad("also " + ul + "http://a.test/x" + noUL + " and")
	rows[3] = pad("go " + ul + "ses_other1" + noUL + " " + ul + "ses_nobody" + noUL)
	rows[h-1] = pad("> type here")
	return rows
}

func (v *linkView) Panes(_ Env, w, h int) []PaneRect {
	return []PaneRect{
		{Pane: PaneSidebar, Rect: Rect{0, 0, 9, h}, Edge: 9},
		{Pane: PaneTimeline, Rect: Rect{10, 0, 32, h - 2}, Edge: 10},
		{Pane: PaneComposer, Rect: Rect{10, h - 1, w - 10, 1}, Edge: 10},
	}
}

type linkHarness struct {
	*Headless
	opened []string
	openOK bool
}

func newLinkApp(t *testing.T) *linkHarness { return newLinkAppMouse(t, true) }

func newLinkAppMouse(t *testing.T, mouse bool) *linkHarness {
	t.Helper()
	l := &linkHarness{openOK: true}
	old := LinkOpener
	LinkOpener = func(u string) error {
		l.opened = append(l.opened, u)
		if !l.openOK {
			return errors.New("no browser")
		}
		return nil
	}
	t.Cleanup(func() { LinkOpener = old })
	reg := NewRegistry()
	v := &linkView{}
	reg.Route(store.RouteHome, v)
	reg.Route(store.RouteSession, &v.recorder)
	o := Options{Registry: reg, Runner: &Runner{API: newFakeCore(), Sleep: func(context.Context, time.Duration) error { return errors.New("toasts stay") }}, Prefs: prefs.Default()}
	o.Prefs.Mouse = mouse
	l.Headless = NewHeadless(o, 80, 24)
	l.SendAll(store.SessionsLoaded{Sessions: nil})
	return l
}

func (l *linkHarness) click(x, y int, mod tea.KeyMod) {
	l.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: mod})
	l.Send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: mod})
}

func TestClickOnURLOpensItWithTheOpener(t *testing.T) {
	l := newLinkApp(t)
	l.click(20, 2, 0)
	if len(l.opened) != 1 || l.opened[0] != "http://a.test/x" {
		t.Fatalf("opened %v", l.opened)
	}
}

func TestClickOnAWrappedURLOpensTheWholeAddressFromAnyCell(t *testing.T) {
	const want = "https://example.com/very/long/path?q=1"
	for _, c := range [][2]int{{15, 0}, {40, 0}, {10, 1}, {20, 1}} {
		l := newLinkApp(t)
		l.click(c[0], c[1], 0)
		if len(l.opened) != 1 || l.opened[0] != want {
			t.Fatalf("click %v opened %v", c, l.opened)
		}
	}
}

func TestClickGuards(t *testing.T) {
	l := newLinkApp(t)
	l.click(20, 2, tea.ModCtrl)
	l.click(20, 2, tea.ModShift)
	l.click(20, 2, tea.ModAlt)
	// Press and release on different cells is a drag.
	l.Send(tea.MouseClickMsg{X: 20, Y: 2, Button: tea.MouseLeft})
	l.Send(tea.MouseMotionMsg{X: 22, Y: 2, Button: tea.MouseLeft})
	l.Send(tea.MouseReleaseMsg{X: 22, Y: 2, Button: tea.MouseLeft})
	// Not a left click.
	l.Send(tea.MouseClickMsg{X: 20, Y: 2, Button: tea.MouseRight})
	l.Send(tea.MouseReleaseMsg{X: 20, Y: 2, Button: tea.MouseRight})
	// A click on plain text opens nothing.
	l.click(11, 2, 0)
	if len(l.opened) != 0 {
		t.Fatalf("a guarded click opened %v", l.opened)
	}
}

func TestClickWithTheMouseOffOpensNothing(t *testing.T) {
	l := newLinkAppMouse(t, false)
	l.click(20, 2, 0)
	if len(l.opened) != 0 {
		t.Fatalf("opened %v with the mouse off", l.opened)
	}
}

func TestOpenerFailureShowsTheAddressInAnInfoToast(t *testing.T) {
	l := newLinkApp(t)
	l.openOK = false
	l.click(20, 2, 0)
	ts := l.State().Toasts
	if len(ts) != 1 || ts[0].Level != store.ToastInfo || !strings.Contains(ts[0].Text, "http://a.test/x") {
		t.Fatalf("toasts %+v", ts)
	}
}

func TestSessionLinkSwitchesToAListedSessionOnly(t *testing.T) {
	l := newLinkApp(t)
	l.Send(store.SessionsLoaded{Sessions: []wire.SessionInfo{{ID: "ses_other1"}}})
	l.click(14, 3, 0)
	if r := l.State().Route; r.Kind != store.RouteSession || r.SessionID != "ses_other1" {
		t.Fatalf("route %+v", r)
	}
}

func TestSessionLinkOfAnUnknownSessionStaysText(t *testing.T) {
	l := newLinkApp(t)
	l.Send(store.SessionsLoaded{Sessions: []wire.SessionInfo{{ID: "ses_other1"}}})
	l.click(26, 3, 0)
	if r := l.State().Route; r.Kind == store.RouteSession {
		t.Fatalf("an unknown session opened: %+v", r)
	}
}

func TestViewMediaIsDisabledWithoutMediaAndExplainsWhy(t *testing.T) {
	l := newLinkApp(t)
	if !keys.Disabled(keys.ActViewMedia) {
		t.Fatal("View media is enabled outside a session")
	}
	l.Send(RunAction{Action: keys.ActViewMedia})
	if got := toastTexts(l.Headless); len(got) != 1 || !strings.Contains(got[0], "session") {
		t.Fatalf("toasts %v", got)
	}
}

func TestViewMediaOpensTheGalleryOfALoadedSession(t *testing.T) {
	l := newLinkApp(t)
	l.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "a"}})
	l.Send(store.MessagesLoaded{SessionID: "a", Messages: []wire.MessageWithParts{{
		Message: wire.Message{ID: "m1", SessionID: "a", Role: "user"},
		Parts:   []wire.Part{{ID: "p1", MessageID: "m1", SessionID: "a", Type: "attachment", Data: []byte(`{"name":"notes.pdf","mime":"application/pdf"}`)}},
	}}})
	l.Send(store.ToastExpired{ID: 999}) // any non-mouse message syncs the palette state
	if keys.Disabled(keys.ActViewMedia) {
		t.Fatal("View media stays disabled although the session has an attachment")
	}
	l.Send(RunAction{Action: keys.ActViewMedia})
	if scr := screen(l.Headless, 80, 24); !strings.Contains(scr, "Media 1/1") || !strings.Contains(scr, "notes.pdf") {
		t.Fatalf("gallery not shown:\n%s", scr)
	}
	l.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	l.Send(store.ToastExpired{ID: 999})
	l.Send(RunAction{Action: keys.ActViewMedia}) // a second time works as well
	if scr := screen(l.Headless, 80, 24); !strings.Contains(scr, "Media 1/1") {
		t.Fatalf("gallery not shown the second time:\n%s", scr)
	}
}
