package session

import (
	tea "charm.land/bubbletea/v2"

	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func projEnv(pending map[string]int) app.Env {
	st := store.State{
		Projects:    []store.Project{{ID: "p1", Name: "alpha"}, {ID: "p2", Name: "beta"}},
		SessionList: []store.SessionSummary{{ID: "s2", Title: "busy one", Busy: true}},
		Pending:     pending,
	}
	return app.Env{State: st, Now: time.Unix(0, 0)}
}

func loadProjects(t *testing.T, env app.Env) {
	t.Helper()
	resetSidebarProjects()
	t.Cleanup(resetSidebarProjects)
	out, ok := projSide.message(env, app.SidebarProjectsLoaded{Projects: []api.Project{
		{ID: "p1", Name: "alpha", Current: true}, {ID: "p2", Name: "beta"}}})
	if !ok {
		t.Fatal("the projects message was not handled")
	}
	// The current project is expanded and its sessions are requested.
	if len(out.Effects) != 1 || out.Effects[0].Kind != app.EffSidebarSessions || out.Effects[0].Args["project_id"] != "p1" {
		t.Fatalf("effects %+v", out.Effects)
	}
}

func TestProjectsSectionIsHiddenUntilKnown(t *testing.T) {
	resetSidebarProjects()
	t.Cleanup(resetSidebarProjects)
	if got := projectsSidebar(app.Env{}, "s", 30); got != nil {
		t.Fatalf("section before the load: %q", got)
	}
}

func TestProjectsSectionListsProjectsAndSessions(t *testing.T) {
	env := projEnv(map[string]int{"s1": 2})
	loadProjects(t, env)
	projSide.message(env, app.SidebarSessionsLoaded{ProjectID: "p1", Sessions: []wire.SessionInfo{
		{ID: "s1", ProjectID: "p1", Title: "fix tests"}, {ID: "s2", ProjectID: "p1", Title: "busy one"}, {ID: "s3", ProjectID: "p1"}}})
	lines := projectsSidebar(env, "s3", 40)
	plain := make([]string, len(lines))
	for i, l := range lines {
		plain[i] = stripColors(l)
	}
	for i := range plain {
		plain[i] = strings.TrimRight(plain[i], " ")
	}
	want := []string{"Projects", "  ▀▀ alpha", "    • fix tests", "    ● busy one", "    ■ (untitled)", "    + New session", "  ▀▀ beta"}
	if strings.Join(plain, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", plain, want)
	}
	// The current project is in the primary token, the other is not; a pending request shows no badge (Requirement 8.11).
	th, _ := theme.Bellu()
	pc, _ := th.ColorAt(theme.Dark, "primary", theme.Truecolor)
	if !strings.Contains(lines[1], render.FG(pc.R, pc.G, pc.B)+"\x1b[1malpha") || strings.Contains(lines[6], render.FG(pc.R, pc.G, pc.B)+"\x1b[1mbeta") {
		t.Fatalf("primary marks the wrong rows: %q", lines)
	}
}

func TestProjectsSelectExpandsOpensAndCreates(t *testing.T) {
	env := projEnv(nil)
	loadProjects(t, env)
	projSide.message(env, app.SidebarSessionsLoaded{ProjectID: "p1", Sessions: []wire.SessionInfo{{ID: "s1", ProjectID: "p1", Title: "one"}}})

	// Nothing is selected until the cursor moves.
	if out := projSide.selectRow(env); len(out.Effects)+len(out.Msgs) != 0 {
		t.Fatalf("select without a cursor: %+v", out)
	}
	projSide.move(env, 1) // alpha
	out := projSide.selectRow(env)
	if len(out.Effects) != 0 || len(SidebarProjectRows(env)) != 2 { // alpha collapsed: alpha, beta
		t.Fatalf("collapse: %+v rows %d", out, len(SidebarProjectRows(env)))
	}
	out = projSide.selectRow(env) // expand again: the sessions are read again
	if len(out.Effects) != 1 || out.Effects[0].Args["project_id"] != "p1" {
		t.Fatalf("expand: %+v", out)
	}
	projSide.move(env, 1) // the session row
	out = projSide.selectRow(env)
	nav, ok := out.Msgs[0].(store.Navigate)
	if len(out.Msgs) != 1 || !ok || nav.Route.Kind != store.RouteSession || nav.Route.SessionID != "s1" {
		t.Fatalf("open: %+v", out)
	}
	// The new-session key on a session row creates in that session's project.
	out = projSide.newSession(env)
	if len(out.Effects) != 1 || out.Effects[0].Kind != app.EffSidebarNewSession || out.Effects[0].Args["project_id"] != "p1" {
		t.Fatalf("new: %+v", out)
	}
	projSide.move(env, 1) // the `+ New session` row of alpha: Enter creates in alpha
	out = projSide.selectRow(env)
	if len(out.Effects) != 1 || out.Effects[0].Kind != app.EffSidebarNewSession || out.Effects[0].Args["project_id"] != "p1" {
		t.Fatalf("select on the new row: %+v", out)
	}
	projSide.move(env, 1) // beta
	out = projSide.newSession(env)
	if out.Effects[0].Args["project_id"] != "p2" {
		t.Fatalf("new on beta: %+v", out)
	}
}

func TestProjectsNewSessionOpensIt(t *testing.T) {
	env := projEnv(nil)
	loadProjects(t, env)
	out, ok := projSide.message(env, app.SidebarSessionCreated{ProjectID: "p2", Session: wire.SessionInfo{ID: "n1", ProjectID: "p2"}})
	if !ok || len(out.Msgs) != 2 {
		t.Fatalf("%+v", out)
	}
	if c, ok := out.Msgs[0].(store.SessionCreated); !ok || c.Data.Session.ID != "n1" {
		t.Fatalf("msg 0 %+v", out.Msgs[0])
	}
	if n, ok := out.Msgs[1].(store.Navigate); !ok || n.Route.SessionID != "n1" {
		t.Fatalf("msg 1 %+v", out.Msgs[1])
	}
	out, _ = projSide.message(env, app.SidebarSessionCreated{ProjectID: "p2", Err: "denied", Request: "POST /api/session 403"})
	if t0, ok := out.Msgs[0].(store.ToastShown); !ok || t0.Level != store.ToastError || !strings.Contains(t0.Text, "denied") || !strings.Contains(t0.Text, "POST /api/session 403") {
		t.Fatalf("failure: %+v", out)
	}
}

func TestProjectsFailureNamesRequestAndKeepsLoadedProjects(t *testing.T) {
	env := projEnv(nil)
	resetSidebarProjects()
	t.Cleanup(resetSidebarProjects)
	projSide.message(env, app.SidebarProjectsLoaded{Err: "down", Request: "GET /api/project 500"})
	got := stripColors(strings.Join(projectsSidebar(env, "s", 60), "\n"))
	if !strings.Contains(got, "Could not load projects: down") || !strings.Contains(got, "GET /api/project 500") {
		t.Fatalf("%s", got)
	}
	loadProjects(t, env)
	projSide.message(env, app.SidebarProjectsLoaded{Err: "down again"})
	got = stripColors(strings.Join(projectsSidebar(env, "s", 60), "\n"))
	if !strings.Contains(got, "alpha") || !strings.Contains(got, "down again") {
		t.Fatalf("a failed reload dropped the loaded projects:\n%s", got)
	}
}

// sidebarRow returns the line of the sidebar that contains text.
func sidebarRow(t *testing.T, lines []string, text string) int {
	t.Helper()
	for i, l := range lines {
		if strings.Contains(stripColors(l), text) {
			return i
		}
	}
	t.Fatalf("no sidebar line with %q:\n%s", text, stripColors(strings.Join(lines, "\n")))
	return -1
}

func projectsClickEnv(t *testing.T) (*View, app.Env) {
	t.Helper()
	t.Cleanup(clearSidebarGeom)
	env := projEnv(nil)
	loadProjects(t, env)
	projSide.message(env, app.SidebarSessionsLoaded{ProjectID: "p1", Sessions: []wire.SessionInfo{
		{ID: "s1", ProjectID: "p1", Title: "one"}, {ID: "s2", ProjectID: "p1", Title: "two"}}})
	return New(Deps{}), env
}

func TestSidebarProjectsMouseExpandsOpensAndCreates(t *testing.T) {
	v, env := projectsClickEnv(t)
	click := func(text string) app.Outcome {
		t.Helper()
		lines := v.renderSidebar(env, "s1", sidebarWidth, 60)
		return v.Mouse(env, dialogs.Mouse{X: 4, Y: sidebarRow(t, lines, text)})
	}
	// A click on a session row opens that session.
	out := click("two")
	nav, ok := firstMsg[store.Navigate](out)
	if !ok || nav.Route.Kind != store.RouteSession || nav.Route.SessionID != "s2" {
		t.Fatalf("session click: %+v", out)
	}
	// A click on the `+ New session` row of an expanded project creates a session in it.
	out = click(SidebarNewSessionText)
	if len(out.Effects) != 1 || out.Effects[0].Kind != app.EffSidebarNewSession || out.Effects[0].Args["project_id"] != "p1" {
		t.Fatalf("new session click: %+v", out)
	}
	// A click on an expanded project row collapses it; on a collapsed one expands it and reads its sessions.
	out = click("alpha")
	if len(out.Effects) != 0 || len(SidebarProjectRows(env)) != 2 {
		t.Fatalf("collapse: %+v rows %d", out, len(SidebarProjectRows(env)))
	}
	out = click("beta")
	if len(out.Effects) != 1 || out.Effects[0].Kind != app.EffSidebarSessions || out.Effects[0].Args["project_id"] != "p2" {
		t.Fatalf("expand: %+v", out)
	}
	// The heading, a click right of the sidebar and a click above the section do nothing.
	lines := v.renderSidebar(env, "s1", sidebarWidth, 60)
	for _, c := range [][2]int{{4, sidebarRow(t, lines, SidebarProjectsHeading)}, {sidebarWidth, sidebarRow(t, lines, "alpha")}, {4, 1}} {
		if o := v.Mouse(env, dialogs.Mouse{X: c[0], Y: c[1]}); len(o.Msgs)+len(o.Effects) != 0 {
			t.Errorf("click %v was handled: %+v", c, o)
		}
	}
}

func firstMsg[T any](o app.Outcome) (T, bool) {
	for _, m := range o.Msgs {
		if v, ok := m.(T); ok {
			return v, true
		}
	}
	var z T
	return z, false
}

func TestSidebarProjectsWheelScrollsAnOverflowingSidebar(t *testing.T) {
	v, env := projectsClickEnv(t)
	const h = 6
	first := v.renderSidebar(env, "s1", sidebarWidth, h)
	if len(first) != h {
		t.Fatalf("sidebar height %d", len(first))
	}
	if v.sbScroll != 0 {
		t.Fatalf("scroll %d before the wheel", v.sbScroll)
	}
	out := v.Mouse(env, dialogs.Mouse{X: 3, Y: 5, Wheel: 1, Rows: 3})
	if len(out.Msgs)+len(out.Effects) != 0 {
		t.Fatalf("wheel: %+v", out)
	}
	if v.sbScroll != 3 {
		t.Fatalf("scroll %d after one wheel step of 3 rows", v.sbScroll)
	}
	second := v.renderSidebar(env, "s1", sidebarWidth, h)
	if stripColors(second[0]) != stripColors(first[3]) {
		t.Fatalf("the sidebar did not move up 3 lines: %q vs %q", second[0], first[3])
	}
	// The wheel up returns, never past the first line; the wheel stops at the end.
	v.Mouse(env, dialogs.Mouse{X: 3, Y: 5, Wheel: -1, Rows: 50})
	v.renderSidebar(env, "s1", sidebarWidth, h)
	if v.sbScroll != 0 {
		t.Fatalf("scroll %d after wheel up", v.sbScroll)
	}
	v.Mouse(env, dialogs.Mouse{X: 3, Y: 5, Wheel: 1, Rows: 500})
	last := v.renderSidebar(env, "s1", sidebarWidth, h)
	if v.sbScroll >= 500 || v.sbScroll == 0 || strings.TrimSpace(stripColors(last[h-1])) == "" {
		t.Fatalf("scroll %d at the end, last line %q", v.sbScroll, last[h-1])
	}
	// A click after the scroll lands on the row drawn at that line.
	y := sidebarRow(t, last, "two")
	if nav, ok := firstMsg[store.Navigate](v.Mouse(env, dialogs.Mouse{X: 4, Y: y})); !ok || nav.Route.SessionID != "s2" {
		t.Fatalf("click after scroll: %+v", nav)
	}
	// A sidebar that fits does not take the wheel: it goes to the timeline.
	v.sbScroll = 0
	v.renderSidebar(env, "s1", sidebarWidth, 80)
	v.Mouse(env, dialogs.Mouse{X: 3, Y: 5, Wheel: 1, Rows: 3})
	if v.sbScroll != 0 {
		t.Fatalf("a sidebar that fits scrolled to %d", v.sbScroll)
	}
}

func TestSidebarProjectsRowsTakeMouseClicksThroughTheApp(t *testing.T) {
	r := newRig(t, 150, 40, textMsg("m1", "s1", "user", 1, "hello"))
	resetSidebarProjects()
	t.Cleanup(resetSidebarProjects)
	t.Cleanup(clearSidebarGeom)
	env := app.Env{State: r.h.State()}
	projSide.message(env, app.SidebarProjectsLoaded{Projects: []api.Project{{ID: "p1", Name: "alpha", Current: true}, {ID: "p2", Name: "beta"}}})
	projSide.message(env, app.SidebarSessionsLoaded{ProjectID: "p1", Sessions: []wire.SessionInfo{
		{ID: "s1", ProjectID: "p1", Title: "Work"}, {ID: "s2", ProjectID: "p1", Title: "Other"}}})
	r.h.Send(store.ToastExpired{ID: 999}) // any redraw: the sidebar is docked at 150 columns
	rowOf := func(text string) int {
		t.Helper()
		in := false
		for y, l := range strings.Split(r.screen(), "\n") {
			if strings.HasPrefix(l, SidebarProjectsHeading) {
				in = true
			}
			if in && strings.Contains(l[:min(len(l), sidebarWidth)], text) {
				return y
			}
		}
		t.Fatalf("no %q in the Projects section:\n%s", text, r.screen())
		return -1
	}
	click := func(text string) { r.h.Send(tea.MouseClickMsg{X: 4, Y: rowOf(text), Button: tea.MouseLeft}) }
	// A click on a project row collapses it, and on it again expands it.
	click("alpha")
	r.wantNot(t, "+ New session")
	click("alpha")
	r.want(t, "+ New session")
	// A click on a session row opens that session.
	click("Other")
	if got := r.h.State().Route; got.Kind != store.RouteSession || got.SessionID != "s2" {
		t.Fatalf("route after the click: %+v", got)
	}
}

// The session keys go past the last session of a project into the next one:
// it expands, its sessions load, and the first opens. A collapsed project
// keeps the open session in sight.
func TestSessionKeysCrossProjectsAndKeepTheOpenSession(t *testing.T) {
	env := projEnv(nil)
	loadProjects(t, env)
	projSide.message(env, app.SidebarSessionsLoaded{ProjectID: "p1", Sessions: []wire.SessionInfo{{ID: "s1", ProjectID: "p1", Title: "one"}}})
	env.State.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	out := projSide.stepSession(env, 1)
	if len(out.Effects) != 1 || out.Effects[0].Args["project_id"] != "p2" {
		t.Fatalf("the next project was not loaded: %+v", out)
	}
	got, _ := projSide.message(env, app.SidebarSessionsLoaded{ProjectID: "p2", Sessions: []wire.SessionInfo{{ID: "s9", ProjectID: "p2", Title: "nine"}}})
	if nav, ok := firstMsg[store.Navigate](got); !ok || nav.Route.SessionID != "s9" {
		t.Fatalf("the first session of the next project did not open: %+v", got)
	}
	// Collapse alpha while s1 is open: s1 stays listed under it.
	projSide.expanded["p1"] = false
	var titles []string
	for _, r := range SidebarProjectRows(env) {
		titles = append(titles, r.Text)
	}
	if strings.Join(titles, "|") != "alpha|one|beta|nine|+ New session" {
		t.Fatalf("rows %q", titles)
	}
}
