package routes

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// nullAPI answers every Core call of the runner with nothing.
type nullAPI struct{}

func (nullAPI) Messages(context.Context, string) ([]wire.MessageWithParts, error) { return nil, nil }
func (nullAPI) Permissions(context.Context) ([]wire.PermissionRequest, error)     { return nil, nil }
func (nullAPI) Questions(context.Context) ([]wire.QuestionRequest, error)         { return nil, nil }
func (nullAPI) AllSessions(context.Context) ([]wire.SessionInfo, error)           { return nil, nil }
func (nullAPI) ReplyPermission(context.Context, string, string, wire.PermissionReply) error {
	return nil
}
func (nullAPI) ReplyQuestion(context.Context, string, string, [][]string) error { return nil }
func (nullAPI) PatchConfig(context.Context, map[string]any) (api.Config, error) {
	return api.Config{}, nil
}

type fakeDiff struct{ calls []string }

func (f *fakeDiff) DiffTurn(_ context.Context, sid, mid string) ([]wire.FileChange, error) {
	f.calls = append(f.calls, sid+"|"+mid)
	return []wire.FileChange{
		{Path: "pkg/a.go", Status: "modified", Additions: 1, Deletions: 1, Patch: "@@ -1,2 +1,2 @@\n x\n-a\n+b\n"},
		{Path: "pkg/b.go", Status: "added", Additions: 1, Patch: "@@ -0,0 +1,1 @@\n+z\n"},
	}, nil
}

func dkey(s string) tea.KeyPressMsg {
	r := []rune(s)
	if len(r) == 1 {
		return tea.KeyPressMsg{Code: r[0], Text: s}
	}
	return tea.KeyPressMsg{Code: tea.KeyEscape}
}

func drows(h *app.Headless) string {
	return strings.Join(termtest.New(h, 100, 30).Grid().Rows(), "\n")
}

func TestDiffRouteRegistered(t *testing.T) {
	found := false
	for _, id := range IDs() {
		found = found || id == PageDiff
	}
	if !found {
		t.Fatalf("diff is not registered: %v", IDs())
	}
}

func TestOpenDiffHandler(t *testing.T) {
	out := openDiff(nil, app.Env{State: store.State{Route: store.Route{Kind: store.RouteSession, SessionID: "s9"}}}, keys.ActDiffOpen)
	nav, ok := out.Msgs[0].(store.Navigate)
	if !ok || nav.Route.Page != PageDiff || nav.Route.Kind != store.RoutePage || nav.Route.SessionID != "s9" {
		t.Fatalf("outcome %#v", out)
	}
	out = openDiff(nil, app.Env{State: store.State{Route: store.Route{Kind: store.RouteHome}}}, keys.ActDiffOpen)
	if toast, ok := out.Msgs[0].(store.ToastShown); !ok || toast.Text != NoSessionForDiff {
		t.Fatalf("outside a session: %#v", out)
	}
}

// The screen opens from a route change, loads through the effect, takes keys
// from the key table and returns to the session on esc.
func TestDiffRouteEndToEnd(t *testing.T) {
	reg := app.NewRegistry()
	Install(reg)
	api := &fakeDiff{}
	runner := &app.Runner{API: nullAPI{}}
	app.RegisterDiffEffects(runner, api)
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: prefs.Default(),
		Start: []any{store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: PageDiff, SessionID: "s1"}}}}, 100, 30)
	if len(api.calls) != 1 || api.calls[0] != "s1|" {
		t.Fatalf("load calls %v", api.calls)
	}
	s := drows(h)
	for _, want := range []string{"Diff", "Session", "pkg/", "a.go", "b.go", "@@ -1,2 +1,2 @@", "0/2"} {
		if !strings.Contains(s, want) {
			t.Fatalf("screen lacks %q:\n%s", want, s)
		}
	}
	h.Send(dkey("n"))
	h.Send(dkey("m"))
	s = drows(h)
	if !strings.Contains(s, "1/2") || !strings.Contains(s, "@@ -0,0 +1,1 @@") {
		t.Fatalf("after n and m:\n%s", s)
	}
	h.Send(dkey("?"))
	if s = drows(h); !strings.Contains(s, "Diff viewer keys") {
		t.Fatalf("help dialog missing:\n%s", s)
	}
	h.Send(dkey("q")) // closes the dialog, not the screen
	if st := h.State(); st.Route.Kind != store.RoutePage || len(st.Dialogs) != 0 {
		t.Fatalf("route %+v dialogs %v", st.Route, st.Dialogs)
	}
	h.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	if r := h.State().Route; r.Kind != store.RouteSession || r.SessionID != "s1" {
		t.Fatalf("esc should return to the session, route %+v", r)
	}
}

// Full screen mode of the viewer takes the footer row of the root: the route
// draws all 30 rows, and the footer comes back when the mode ends.
func TestDiffFullScreenTakesTheFooterRow(t *testing.T) {
	reg := app.NewRegistry()
	Install(reg)
	runner := &app.Runner{API: nullAPI{}}
	app.RegisterDiffEffects(runner, &fakeDiff{})
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: prefs.Default(),
		Start: []any{store.Navigate{Route: store.Route{Kind: store.RoutePage, Page: PageDiff, SessionID: "s1"}}}}, 100, 30)
	last := func() string {
		rows := termtest.New(h, 100, 30).Grid().Rows()
		return strings.TrimSpace(rows[len(rows)-1])
	}
	if last() != "reconnecting" { // the root's footer row
		t.Fatalf("the last row is not the footer before full screen: %q", last())
	}
	h.Send(app.RunAction{Action: keys.ActDiffFullscreen})
	if last() == "reconnecting" {
		t.Fatalf("the last row is still the footer in full screen:\n%s", drows(h))
	}
	h.Send(app.RunAction{Action: keys.ActDiffFullscreen})
	if last() != "reconnecting" {
		t.Fatalf("the footer row did not come back: %q", last())
	}
}
