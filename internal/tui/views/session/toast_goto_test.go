package session

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// click sends a left click on the first cell of text in the screen.
func (r *rig) clickText(t *testing.T, text string) {
	t.Helper()
	for y, row := range r.rows() {
		if i := strings.Index(row, text); i >= 0 {
			r.h.Send(tea.MouseClickMsg{X: render.Width(row[:i]) + 1, Y: y, Button: tea.MouseLeft})
			return
		}
	}
	t.Fatalf("no %q on the screen:\n%s", text, r.screen())
}

func (r *rig) count(text string) int {
	n := 0
	for _, row := range r.rows() {
		if strings.Contains(row, text) {
			n++
		}
	}
	return n
}

func (r *rig) toTop() {
	r.v.per["s1"].scroll = store.ScrollState{AnchorRow: "m1/m1-p"}
}

// The toast of a session error offers `Go to error`; clicking the button opens
// the session and shows the row of that error.
func TestSessionErrorToastButtonGoesToTheErrorRow(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	raw, _ := json.Marshal("quota exceeded for the model")
	r.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
	r.h.Send(store.SessionError{Data: wire.SessionErrorData{SessionID: "s1", Error: raw}})
	r.toTop()
	ts := r.h.State().Toasts
	if len(ts) != 1 || len(ts[0].Actions) != 1 || ts[0].Actions[0].Args[store.ToastArgAnchor] != "x/error/0" {
		t.Fatalf("toasts %+v", ts)
	}
	r.want(t, "[Go to error]")
	// Control: opening the session without the jump does not show the row.
	c := newRig(t, 100, 20, manyLines(60)...)
	c.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
	c.h.Send(store.SessionError{Data: wire.SessionErrorData{SessionID: "s1", Error: raw}})
	c.toTop()
	c.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "s1"}})
	if n := c.count("quota exceeded"); n != 1 { // the toast alone
		t.Fatalf("control shows the text %d times:\n%s", n, c.screen())
	}
	r.clickText(t, "[Go to error]")
	if rt := r.h.State().Route; rt.Kind != store.RouteSession || rt.SessionID != "s1" {
		t.Fatalf("route %+v", rt)
	}
	if n := r.count("quota exceeded"); n != 1 { // the row, the toast is gone
		t.Fatalf("the error row shows %d times:\n%s", n, r.screen())
	}
	if len(r.h.State().Toasts) != 0 {
		t.Fatal("the toast stayed")
	}
}

// The notice of a permission request in another session offers `Go to
// request`; the button lands on the row of the call that waits for the reply.
func TestPermissionNoticeButtonGoesToTheRequestRow(t *testing.T) {
	msgs := manyLines(60)
	msgs[29] = toolMsg("mq", "s1", 30, "read", "awaiting_permission", map[string]any{"path": "/x/needle.go"}, nil)
	r := newRig(t, 100, 20, msgs...)
	r.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
	r.h.Send(store.PermissionRequested{Data: wire.PermissionRequest{ID: "p1", SessionID: "s1", Tool: "read", Target: "/x/needle.go"}})
	ts := r.h.State().Toasts
	if len(ts) != 1 || len(ts[0].Actions) != 1 || ts[0].Actions[0].Label != store.GoToRequestLabel {
		t.Fatalf("toasts %+v", ts)
	}
	r.toTop()
	r.wantNot(t, "needle.go")
	r.clickText(t, "[Go to request]")
	if rt := r.h.State().Route; rt.Kind != store.RouteSession || rt.SessionID != "s1" {
		t.Fatalf("route %+v", rt)
	}
	r.want(t, "needle.go")
}

// The key runs the same jump as the button.
func TestToastActionKeyJumpsToTheError(t *testing.T) {
	r := newRig(t, 100, 20, manyLines(60)...)
	raw, _ := json.Marshal("disk full")
	r.h.Send(store.Navigate{Route: store.Route{Kind: store.RouteHome}})
	r.h.Send(store.SessionError{Data: wire.SessionErrorData{SessionID: "s1", Error: raw}})
	r.toTop()
	r.h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl}) // the leader key
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyTab})
	r.want(t, "disk full")
}
