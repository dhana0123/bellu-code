package session

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func noticeMsg(id string, seq int64, source, state, child, text string) wire.MessageWithParts {
	m := textMsg(id, "s1", "assistant", seq, text)
	m.Message.Notice = &wire.Notice{Source: source, State: state, SessionID: child}
	return m
}

func TestNoticeRowsDrawAndASubagentRowOpensTheChildSession(t *testing.T) {
	r := newRig(t, 100, 24,
		textMsg("m1", "s1", "user", 1, "go"),
		noticeMsg("m2", 2, "subagent", "completed", "ses_child", "map the repo"),
		noticeMsg("m3", 3, "shell", "error", "", "make test"),
		noticeMsg("m4", 4, "goal", "", "", "ship the release"),
	)
	r.want(t, "↳ Subagent finished · map the repo", "! Shell failed · make test", "◎ ship the release")
	click := func(text string) {
		x, y := noticeCell(t, r, text)
		r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if rt := r.h.State().Route; rt.SessionID == "ses_child" {
			t.Fatalf("the press alone navigated to %+v", rt)
		}
		r.h.Send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	click("Shell failed")
	click("ship the release")
	if rt := r.h.State().Route; rt.Kind != store.RouteSession || rt.SessionID != "s1" {
		t.Fatalf("a shell or goal notice moved the route: %+v", rt)
	}
	click("Subagent finished")
	if rt := r.h.State().Route; rt.Kind != store.RouteSession || rt.SessionID != "ses_child" {
		t.Fatalf("route after the click: %+v", rt)
	}
}

func noticeCell(t *testing.T, r *rig, text string) (x, y int) {
	t.Helper()
	for y, l := range strings.Split(r.screen(), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return len([]rune(l[:i])) + 1, y
		}
	}
	t.Fatalf("no %q on screen:\n%s", text, r.screen())
	return 0, 0
}

func TestNoticeRowDragDoesNotOpenTheChildSession(t *testing.T) {
	r := newRig(t, 100, 24,
		textMsg("m1", "s1", "user", 1, "go"),
		noticeMsg("m2", 2, "subagent", "completed", "ses_child", "map the repo"),
	)
	x, y := noticeCell(t, r, "Subagent finished")
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseMotionMsg{X: x + 6, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseReleaseMsg{X: x + 6, Y: y, Button: tea.MouseLeft})
	if rt := r.h.State().Route; rt.SessionID != "s1" {
		t.Fatalf("a drag from the notice row navigated: %+v", rt)
	}
	// A drag that returns to the pressed cell still counts as a drag.
	r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseMotionMsg{X: x + 3, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.h.Send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if rt := r.h.State().Route; rt.SessionID != "s1" {
		t.Fatalf("a drag that came back navigated: %+v", rt)
	}
}
