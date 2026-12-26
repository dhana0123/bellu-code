package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// targetView records the GoToTarget messages the root offers to views.
type targetView struct {
	recorder
	got []GoToTarget
}

func (v *targetView) Message(_ Env, msg any) Outcome {
	if g, ok := msg.(GoToTarget); ok {
		v.got = append(v.got, g)
	}
	return Outcome{}
}

func newTargetApp(t *testing.T) (*Headless, *recorder, *targetView) {
	t.Helper()
	reg := NewRegistry()
	sess := &targetView{}
	reg.Route(store.RouteSession, sess)
	h, home := newHome(t, Options{Registry: reg})
	return h, home, sess
}

func errorToast(h *Headless, session, anchor string) {
	h.Send(store.ToastShown{Level: store.ToastError, Text: "boom", At: h.m.nowMS(), Actions: []store.ToastAction{{
		Label: store.GoToErrorLabel, Action: store.ActGoToError,
		Args: map[string]string{store.ToastArgSession: session, store.ToastArgAnchor: anchor}}}})
}

// buttonColumn finds the first screen column of text in row y of the frame.
func buttonColumn(t *testing.T, h *Headless, y int, text string) int {
	t.Helper()
	rows := strings.Split(render.Plain(h.View()), "\n")
	if y >= len(rows) {
		t.Fatalf("row %d of %d", y, len(rows))
	}
	i := strings.Index(rows[y], text)
	if i < 0 {
		t.Fatalf("row %d lacks %q: %q", y, text, rows[y])
	}
	return render.Width(rows[y][:i])
}

// A toast with an action draws a `[label]` button after its text; a toast
// without one is drawn as before (Requirement 21.82).
func TestToastDrawsActionAsButton(t *testing.T) {
	h, _, _ := newTargetApp(t)
	h.Send(store.ToastShown{Level: store.ToastInfo, Text: "plain", At: h.m.nowMS()})
	y := h.m.layout().Toasts.Y
	rows := strings.Split(render.Plain(h.View()), "\n")
	if got := strings.TrimSpace(rows[y]); got != "i plain" {
		t.Fatalf("plain toast drew %q", got)
	}
	errorToast(h, "s1", "m1/p1")
	y = h.m.layout().Toasts.Y + 1
	rows = strings.Split(render.Plain(h.View()), "\n")
	if got := strings.TrimSpace(rows[y]); got != "x boom  [Go to error]" {
		t.Fatalf("toast with a button drew %q", got)
	}
	if w := render.Width(rows[y]); w != 80 {
		t.Fatalf("row is %d cells wide", w)
	}
}

// The button is drawn in the primary token; the text keeps its look.
func TestToastButtonUsesPrimaryToken(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	h, _, _ := newTargetApp(t)
	errorToast(h, "s1", "m1/p1")
	if !strings.Contains(h.View(), Paint("primary", "[Go to error]")) {
		t.Fatalf("button is not painted with primary: %q", h.View())
	}
}

// The text gives way to the buttons on a narrow row, and a row too narrow for
// them draws the text alone.
func TestToastTextYieldsToButtons(t *testing.T) {
	ts := store.Toast{Level: store.ToastError, Text: strings.Repeat("a", 60),
		Actions: []store.ToastAction{{Label: "Go to error", Action: store.ActGoToError}}}
	v := layoutToast(ts, 40)
	if render.Width(v.plain) != 40 || !strings.HasSuffix(v.plain, "[Go to error]") || len(v.spans) != 1 {
		t.Fatalf("%q %v", v.plain, v.spans)
	}
	v = layoutToast(ts, 12)
	if len(v.spans) != 0 || strings.Contains(v.plain, "[") {
		t.Fatalf("buttons on a 12 cell row: %q", v.plain)
	}
}

// A click on the button runs the action, opens the session and hands the
// anchor to the views; a click on the text only dismisses.
func TestClickOnToastButtonRunsTheAction(t *testing.T) {
	h, _, sess := newTargetApp(t)
	errorToast(h, "s1", "m1/p1")
	y := h.m.layout().Toasts.Y
	x := buttonColumn(t, h, y, "[Go to error]")
	h.Send(tea.MouseClickMsg{X: x + 2, Y: y, Button: tea.MouseLeft})
	if len(h.State().Toasts) != 0 {
		t.Fatal("the toast stayed after its action ran")
	}
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "s1" {
		t.Fatalf("route %+v", r)
	}
	if len(sess.got) != 1 || sess.got[0] != (GoToTarget{SessionID: "s1", Anchor: "m1/p1", Action: keys.ActGoToError}) {
		t.Fatalf("target %+v", sess.got)
	}
}

func TestClickOnToastTextOnlyDismisses(t *testing.T) {
	h, home, sess := newTargetApp(t)
	errorToast(h, "s1", "m1/p1")
	y := h.m.layout().Toasts.Y
	x := buttonColumn(t, h, y, "x boom")
	h.Send(tea.MouseClickMsg{X: x + 3, Y: y, Button: tea.MouseLeft})
	if len(h.State().Toasts) != 0 || len(sess.got) != 0 || len(home.actions) != 0 || h.State().Route.Kind != store.RouteHome {
		t.Fatalf("toasts %d, targets %v, actions %v, route %+v", len(h.State().Toasts), sess.got, home.actions, h.State().Route)
	}
}

// An action without a session runs as the key does.
func TestToastActionWithoutSessionRunsTheAction(t *testing.T) {
	h, home, _ := newTargetApp(t)
	h.Send(store.ToastShown{Level: store.ToastWarning, Text: "look", At: h.m.nowMS(),
		Actions: []store.ToastAction{{Label: "Go to request", Action: store.ActGoToRequest}}})
	y := h.m.layout().Toasts.Y
	x := buttonColumn(t, h, y, "[Go to request]")
	h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if len(home.actions) != 1 || home.actions[0] != keys.ActGoToRequest || len(h.State().Toasts) != 0 {
		t.Fatalf("actions %v, toasts %d", home.actions, len(h.State().Toasts))
	}
}

// The toast.action key runs the action of the newest toast that has one.
func TestToastActionKeyRunsNewestAction(t *testing.T) {
	h, _, sess := newTargetApp(t)
	errorToast(h, "s1", "m1/old")
	errorToast(h, "s2", "m2/new")
	h.Send(store.ToastShown{Level: store.ToastInfo, Text: "plain", At: h.m.nowMS()})
	h.Send(RunAction{Action: keys.ActToastAction})
	if len(sess.got) != 1 || sess.got[0].SessionID != "s2" || sess.got[0].Anchor != "m2/new" {
		t.Fatalf("target %+v", sess.got)
	}
	if got := toastTexts(h); len(got) != 2 || got[0] != "boom" || got[1] != "plain" {
		t.Fatalf("toasts %v", got)
	}
}

func TestToastActionKeyWithoutActionAnswersWithAToast(t *testing.T) {
	h, _, _ := newTargetApp(t)
	h.Send(RunAction{Action: keys.ActToastAction})
	if got := toastTexts(h); len(got) != 1 || got[0] != "No toast has an action." {
		t.Fatalf("toasts %v", got)
	}
}
