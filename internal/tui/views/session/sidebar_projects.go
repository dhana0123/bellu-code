package session

import (
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// The Projects section of the sidebar (Requirements 21.149 to 21.151): the
// projects of GET /api/project as rows with the current one in the primary
// token, and under each expanded project the sessions of GET /api/session with
// the `project` query, each with the busy mark and the pending badge.

// Actions of the section. The sidebar is not a focus target of its own, so the
// section keeps a row cursor that these actions move.
const (
	ActSidebarProjNext   keys.Action = "sidebar.projects_next"
	ActSidebarProjPrev   keys.Action = "sidebar.projects_prev"
	ActSidebarProjSelect keys.Action = "sidebar.projects_select"
	ActSidebarProjNew    keys.Action = "sidebar.projects_new"
	// ActSidebarSessionNext and ActSidebarSessionPrev open the next or the
	// previous session of the sidebar list, skipping the project rows.
	ActSidebarSessionNext keys.Action = "sidebar.session_next"
	ActSidebarSessionPrev keys.Action = "sidebar.session_prev"
)

// SidebarProjectsHeading is the first line of the section.
const SidebarProjectsHeading = "Projects"

// SidebarNewSessionText is the row under an expanded project that creates a
// session in it, as the Web_App's `New session in <project>` button does.
const SidebarNewSessionText = "+ New session"

func init() {
	AddSidebarSection("projects", 15, projectsSidebar)
	keys.RegisterGroup("sidebar-projects", []keys.ExtAction{
		{ID: ActSidebarProjNext, Title: "Sidebar projects: next row", Ctx: keys.CtxSession, Key: "<leader>|"},
		{ID: ActSidebarProjPrev, Title: "Sidebar projects: previous row", Ctx: keys.CtxSession, Key: `<leader>\`},
		{ID: ActSidebarProjSelect, Title: "Sidebar projects: expand project or open session", Ctx: keys.CtxSession, Key: "<leader>*"},
		{ID: ActSidebarProjNew, Title: "Sidebar projects: new session in project", Ctx: keys.CtxSession, Key: "<leader>:"},
		{ID: ActSidebarSessionNext, Title: "Sidebar: open the next session", Ctxs: []keys.Context{keys.CtxSession, keys.CtxHome}, Key: "ctrl+down"},
		{ID: ActSidebarSessionPrev, Title: "Sidebar: open the previous session", Ctxs: []keys.Context{keys.CtxSession, keys.CtxHome}, Key: "ctrl+up"},
	})
	app.RegisterHandlers(map[keys.Action]app.Handler{
		ActSidebarProjNext:   func(_ *app.Model, env app.Env, _ keys.Action) app.Outcome { return projSide.move(env, 1) },
		ActSidebarProjPrev:   func(_ *app.Model, env app.Env, _ keys.Action) app.Outcome { return projSide.move(env, -1) },
		ActSidebarProjSelect: func(_ *app.Model, env app.Env, _ keys.Action) app.Outcome { return projSide.selectRow(env) },
		ActSidebarProjNew:    func(_ *app.Model, env app.Env, _ keys.Action) app.Outcome { return projSide.newSession(env) },
		ActSidebarSessionNext: func(_ *app.Model, env app.Env, _ keys.Action) app.Outcome { return projSide.stepSession(env, 1) },
		ActSidebarSessionPrev: func(_ *app.Model, env app.Env, _ keys.Action) app.Outcome { return projSide.stepSession(env, -1) },
	})
	app.RegisterMsgHandler("sidebar-projects", 20, func(_ *app.Model, env app.Env, msg any) (app.Outcome, bool) {
		return projSide.message(env, msg)
	})
	app.RegisterStartEffects(func() []store.Effect { return []store.Effect{store.NewEffect(app.EffSidebarProjects)} })
}

// sideProj is the data of the section. It is read by the render goroutine and
// written by the update goroutine, so a mutex guards it.
type sideProj struct {
	mu       sync.Mutex
	loaded   bool
	err, req string
	projects []api.Project
	sessions map[string][]wire.SessionInfo
	sessErr  map[string]string
	expanded map[string]bool
	asked    map[string]bool // projects whose sessions were requested
	seeded   bool
	cursor   int // row of the cursor, -1 when the cursor is not in the section
	jump     sideJump
	// focus is the id of the row the session keys moved to; the sidebar
	// scrolls it into view on the next frame and clears it.
	focus string
}

// sideJump is a move of the session keys into a project whose sessions are
// loading: the first (dir > 0) or last session opens when they arrive.
type sideJump struct {
	project string
	dir     int
}

var projSide = &sideProj{cursor: -1, sessions: map[string][]wire.SessionInfo{}, sessErr: map[string]string{},
	expanded: map[string]bool{}, asked: map[string]bool{}}

// ProjectRow is one row of the section.
type ProjectRow struct {
	Project   bool
	New       bool   // the `+ New session` row under an expanded project
	ID        string // project id, or session id
	ProjectID string
	Text      string
	Current   bool
	Expanded  bool
	Busy      bool
	Pending   int
	Updated   int64 // last update of a session row, in Unix milliseconds
}

// currentProject is the id of the current project: the first project of the
// state (a switch in the terminal puts it there), or the one the Core marks.
func currentProject(env app.Env, list []api.Project) string {
	if len(env.State.Projects) > 0 {
		return env.State.Projects[0].ID
	}
	for _, p := range list {
		if p.Current {
			return p.ID
		}
	}
	return ""
}

// rows builds the rows. The caller holds s.mu.
func (s *sideProj) rows(env app.Env) []ProjectRow {
	cur := currentProject(env, s.projects)
	live := map[string]store.SessionSummary{}
	for _, x := range env.State.SessionList {
		live[x.ID] = x
	}
	var out []ProjectRow
	for _, p := range s.projects {
		name := p.Name
		if name == "" {
			name = p.Root
		}
		exp := s.expanded[p.ID]
		out = append(out, ProjectRow{Project: true, ID: p.ID, ProjectID: p.ID, Text: name, Current: p.ID == cur, Expanded: exp})
		open := env.State.Route.Kind == store.RouteSession && env.State.Route.SessionID != ""
		for _, x := range s.sessions[p.ID] {
			// A collapsed project still lists the session that is open, so
			// the current session stays in sight.
			if !exp && !(open && x.ID == env.State.Route.SessionID) {
				continue
			}
			t := x.Title
			if strings.TrimSpace(t) == "" {
				t = "(untitled)"
			}
			busy := x.Busy
			if l, ok := live[x.ID]; ok {
				busy = l.Busy
			}
			out = append(out, ProjectRow{ID: x.ID, ProjectID: p.ID, Text: t, Busy: busy, Pending: env.State.PendingCount(x.ID), Updated: x.TimeUpdated})
		}
		if !exp {
			continue
		}
		out = append(out, ProjectRow{New: true, ID: "new:" + p.ID, ProjectID: p.ID, Text: SidebarNewSessionText})
	}
	return out
}

// Rows returns the rows of the section for tests and the which-key help.
func SidebarProjectRows(env app.Env) []ProjectRow {
	projSide.mu.Lock()
	defer projSide.mu.Unlock()
	return projSide.rows(env)
}

func paintTok(env app.Env, tok theme.Token, s string) string {
	paintThm := theme.Or(env.State.Theme.Colors)
	if paintThm == nil || theme.NoColor(os.Getenv) {
		return s
	}
	mode := theme.Dark
	if env.State.Theme.Mode == "light" {
		mode = theme.Light
	}
	c, err := paintThm.ColorAt(mode, tok, theme.Truecolor)
	if err != nil {
		return s
	}
	return render.FG(c.R, c.G, c.B) + s + "\x1b[0m"
}

// projectsSidebar draws the section. It is empty until the project list is
// known, so a sidebar without projects keeps its earlier lines.
func projectsSidebar(env app.Env, sessionID string, w int) []string {
	projSide.mu.Lock()
	defer projSide.mu.Unlock()
	s := projSide
	if !s.loaded && s.err == "" {
		return nil
	}
	out := []string{paintTok(env, "text-weak", SidebarProjectsHeading)}
	hit := []int{-1} // row index of each line of the section, for mouse clicks
	defer func() {
		sidebarGeom.mu.Lock()
		sidebarGeom.proj = hit
		sidebarGeom.mu.Unlock()
	}()
	if s.err != "" {
		out = append(out, paintTok(env, "error", "  Could not load projects: "+s.err))
		hit = append(hit, -1)
		if s.req != "" {
			out = append(out, paintTok(env, "error", "  "+s.req))
			hit = append(hit, -1)
		}
		if !s.loaded {
			return out
		}
	}
	rows := s.rows(env)
	if len(rows) == 0 {
		hit = append(hit, -1)
		return append(out, "  No projects")
	}
	now := env.Now
	for i, r := range rows {
		// The row cursor is a solid square; on the session this view shows
		// the square is its dot (below), so the mark stays empty there.
		mark := "  "
		if i == s.cursor && (r.Project || r.New || r.ID != sessionID) {
			mark = paintTok(env, "primary", "■ ")
		}
		hit = append(hit, i)
		if r.New {
			out = append(out, mark+paintTok(env, "text-weak", render.Truncate("  "+r.Text, w-2)))
			continue
		}
		if r.Project {
			// A colored tile before the project name, as the Web_App marks a project.
			txt := render.Truncate(r.Text, w-5)
			if r.Current {
				txt = paintTok(env, "primary", "\x1b[1m"+txt+"\x1b[22m")
			}
			out = append(out, mark+projectCube(env, projectTone(r.ID))+" "+txt)
			if e := s.sessErr[r.ID]; e != "" && r.Expanded {
				out = append(out, paintTok(env, "error", "      "+e))
				hit = append(hit, -1)
			}
			continue
		}
		dot := paintTok(env, "text-weak", "•")
		if r.Busy { // no pending badge: a pending request shows as the dock (Requirement 8.11)
			dot = paintTok(env, "warning", "●")
		}
		age := ""
		if r.Updated > 0 && !now.IsZero() {
			age = sessionAge(now.UnixMilli() - r.Updated)
		}
		r.Text = app.ShortTitle(r.Text)
		room := max(w-6-render.Width(age)-1, 1)
		title := render.Truncate(r.Text, room)
		if r.ID == sessionID {
			// The session this view shows: a solid square and the title in
			// the primary color.
			title = paintTok(env, "primary", title)
			dot = paintTok(env, "primary", "■")
		}
		gap := max(w-6-render.Width(render.Truncate(r.Text, room))-render.Width(age), 1)
		out = append(out, mark+"  "+dot+" "+title+strings.Repeat(" ", gap)+paintTok(env, "text-weak", age))
	}
	return out
}

// ---- actions ----

func (s *sideProj) move(env app.Env, d int) app.Outcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.rows(env))
	if n == 0 {
		return app.Outcome{}
	}
	switch {
	case s.cursor < 0 && d > 0:
		s.cursor = 0
	case s.cursor < 0:
		s.cursor = n - 1
	default:
		s.cursor = max(0, min(n-1, s.cursor+d))
	}
	return app.Outcome{}
}

// stepSession opens the session d rows away in the sidebar list from the open
// session (or the cursor), skipping project and new-session rows. It moves the
// cursor there.
func (s *sideProj) stepSession(env app.Env, d int) app.Outcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.rows(env)
	// Moving from the open session of a collapsed project expands it, so the
	// keys go through its sessions.
	if env.State.Route.Kind == store.RouteSession {
		for _, r := range rows {
			if !r.Project && !r.New && r.ID == env.State.Route.SessionID && !s.expanded[r.ProjectID] {
				s.expanded[r.ProjectID] = true
				rows = s.rows(env)
				break
			}
		}
	}
	from := s.cursor
	if env.State.Route.Kind == store.RouteSession {
		for i, r := range rows {
			if !r.Project && !r.New && r.ID == env.State.Route.SessionID {
				from = i
			}
		}
	}
	if from < 0 && d < 0 {
		from = len(rows)
	}
	for i := from + d; i >= 0 && i < len(rows); i += d {
		r := rows[i]
		if !r.Project && !r.New {
			s.cursor, s.focus = i, r.ID
			return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: r.ID}}}}
		}
		// A collapsed project on the way: open it and go on into its
		// sessions, loading them first when they are not known yet.
		if r.Project && !r.Expanded {
			if out, ok := s.enterProject(r.ID, d); ok {
				return out
			}
		}
	}
	return app.Outcome{}
}

// enterProject expands a collapsed project the session keys move into and
// opens its first (d > 0) or last session. A project whose sessions are not
// loaded is loaded and entered when they arrive (s.jump). ok is false for a
// project known to have no session, so the keys go on past it.
func (s *sideProj) enterProject(id string, d int) (app.Outcome, bool) {
	list, known := s.sessions[id]
	if known && len(list) == 0 {
		return app.Outcome{}, false
	}
	s.expanded[id] = true
	if !known {
		s.jump = sideJump{project: id, dir: d}
		return app.Outcome{Effects: s.loadSessions(id)}, true
	}
	x := list[0]
	if d < 0 {
		x = list[len(list)-1]
	}
	s.cursor, s.focus = -1, x.ID
	return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: x.ID}}}}, true
}

func (s *sideProj) rowAt(env app.Env) (ProjectRow, bool) {
	rows := s.rows(env)
	if s.cursor < 0 || s.cursor >= len(rows) {
		return ProjectRow{}, false
	}
	return rows[s.cursor], true
}

// selectRow expands or collapses the project under the cursor, or opens the
// session under it (Requirement 21.150).
func (s *sideProj) selectRow(env app.Env) app.Outcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rowAt(env)
	if !ok {
		return app.Outcome{}
	}
	if r.New {
		return app.Outcome{Effects: []store.Effect{store.NewEffect(app.EffSidebarNewSession, "project_id", r.ProjectID)}}
	}
	if !r.Project {
		return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: r.ID}}}}
	}
	s.expanded[r.ID] = !s.expanded[r.ID]
	if s.expanded[r.ID] {
		return app.Outcome{Effects: s.loadSessions(r.ID)}
	}
	return app.Outcome{}
}

// loadSessions asks for the sessions of a project. It asks again each time the
// project is expanded, so the list is as new as the last expansion.
func (s *sideProj) loadSessions(id string) []store.Effect {
	s.asked[id] = true
	return []store.Effect{store.NewEffect(app.EffSidebarSessions, "project_id", id)}
}

// newSession creates a session in the project of the row under the cursor and
// opens it (Requirement 21.151).
func (s *sideProj) newSession(env app.Env) app.Outcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rowAt(env)
	if !ok {
		return app.Outcome{Msgs: []any{store.ToastShown{Level: store.ToastInfo, Text: "Select a project row first.", At: env.Now.UnixMilli()}}}
	}
	return app.Outcome{Effects: []store.Effect{store.NewEffect(app.EffSidebarNewSession, "project_id", r.ProjectID)}}
}

// message handles the answers of the section's effects.
func (s *sideProj) message(env app.Env, msg any) (app.Outcome, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch m := msg.(type) {
	case app.SidebarProjectsLoaded:
		if m.Err != "" {
			s.err, s.req = m.Err, m.Request
			return app.Outcome{}, true
		}
		s.err, s.req, s.loaded, s.projects = "", "", true, m.Projects
		var effs []store.Effect
		if !s.seeded {
			s.seeded = true
			if cur := currentProject(env, m.Projects); cur != "" {
				s.expanded[cur] = true
				effs = s.loadSessions(cur)
			}
		}
		return app.Outcome{Effects: effs}, true
	case app.SidebarSessionsLoaded:
		if m.Err != "" {
			text := m.Err
			if m.Request != "" {
				text += " (" + m.Request + ")"
			}
			s.sessErr[m.ProjectID] = text
			return app.Outcome{}, true
		}
		delete(s.sessErr, m.ProjectID)
		s.sessions[m.ProjectID] = m.Sessions
		if j := s.jump; j.project == m.ProjectID {
			s.jump = sideJump{}
			if len(m.Sessions) > 0 {
				x := m.Sessions[0]
				if j.dir < 0 {
					x = m.Sessions[len(m.Sessions)-1]
				}
				s.focus = x.ID
				return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: x.ID}}}}, true
			}
		}
		return app.Outcome{}, true
	case app.SidebarSessionCreated:
		if m.Err != "" {
			text := m.Err
			if m.Request != "" {
				text += " (" + m.Request + ")"
			}
			return app.Outcome{Msgs: []any{store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText("Could not create the session: " + text), At: env.Now.UnixMilli()}}}, true
		}
		s.expanded[m.ProjectID] = true
		return app.Outcome{
			Msgs: []any{
				store.SessionCreated{Data: wire.SessionData{Session: m.Session}},
				store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: m.Session.ID}},
			},
			Effects: s.loadSessions(m.ProjectID),
		}, true
	}
	return app.Outcome{}, false
}

// sidebarProjectsClick handles a left click at x, y (cells of the route body)
// on a row of the Projects section: a project row expands or collapses the
// project, a session row opens the session, a `+ New session` row creates a
// session in its project (Requirements 21.149 and 21.150). It reports false for
// a click outside the rows, so the click goes on to the other sections.
func sidebarProjectsClick(env app.Env, x, y int) (app.Outcome, bool) {
	sidebarGeom.mu.Lock()
	ok, w, base, off := sidebarGeom.ok, sidebarGeom.width, sidebarGeom.base, sidebarGeom.off
	head, found := sidebarGeom.start["projects"]
	hit := sidebarGeom.proj
	sidebarGeom.mu.Unlock()
	if !ok || !found || x < 0 || x >= w {
		return app.Outcome{}, false
	}
	line := y + off - (base + head)
	if line < 0 || line >= len(hit) || hit[line] < 0 {
		return app.Outcome{}, false
	}
	projSide.mu.Lock()
	if hit[line] >= len(projSide.rows(env)) {
		projSide.mu.Unlock()
		return app.Outcome{}, false
	}
	projSide.cursor = hit[line]
	projSide.mu.Unlock()
	return projSide.selectRow(env), true
}

// resetSidebarProjects clears the section, for tests.
func resetSidebarProjects() {
	projSide.mu.Lock()
	defer projSide.mu.Unlock()
	s := projSide
	s.loaded, s.err, s.req, s.projects, s.seeded, s.cursor = false, "", "", nil, false, -1
	s.sessions, s.sessErr = map[string][]wire.SessionInfo{}, map[string]string{}
	s.expanded, s.asked = map[string]bool{}, map[string]bool{}
}

// projectTones are the tile colors of the projects, picked by the project id.
var projectTones = []theme.Token{"primary", "success", "info", "warning"}

// projectTone is the tile color of a project.
func projectTone(id string) theme.Token {
	h := uint32(0)
	for _, c := range id {
		h = h*31 + uint32(c)
	}
	return projectTones[h%uint32(len(projectTones))]
}

// projectCube is the mark of a project: the Bellu isometric block in its
// tone, two cells wide; a square without color.
func projectCube(env app.Env, tok theme.Token) string {
	th := theme.Or(env.State.Theme.Colors)
	if th == nil || theme.NoColor(os.Getenv) {
		return "■ "
	}
	mode := theme.Dark
	if env.State.Theme.Mode == "light" {
		mode = theme.Light
	}
	c, err := th.ColorAt(mode, tok, theme.Truecolor)
	if err != nil {
		return "■ "
	}
	return render.IsoCube(c)
}


// sessionAge is the age of a session in the short Web_App form: 45s, 16m, 3h, 2d.
func sessionAge(ms int64) string {
	sec := max(ms/1000, 0)
	switch {
	case sec < 60:
		return strconv.FormatInt(sec, 10) + "s"
	case sec < 3600:
		return strconv.FormatInt(sec/60, 10) + "m"
	case sec < 86400:
		return strconv.FormatInt(sec/3600, 10) + "h"
	}
	return strconv.FormatInt(sec/86400, 10) + "d"
}

// focusLine is the line of the Projects section that holds the row the
// session keys moved to, counted from the first line of the section; ok is
// false when there is no such move or its row is not drawn yet. A found row
// clears the move.
func focusLine(env app.Env) (int, bool) {
	projSide.mu.Lock()
	id := projSide.focus
	rows := projSide.rows(env)
	projSide.mu.Unlock()
	if id == "" {
		return 0, false
	}
	idx := -1
	for i, r := range rows {
		if !r.Project && !r.New && r.ID == id {
			idx = i
		}
	}
	sidebarGeom.mu.Lock()
	hit := sidebarGeom.proj
	sidebarGeom.mu.Unlock()
	for line, h := range hit {
		if h == idx && idx >= 0 {
			projSide.mu.Lock()
			projSide.focus = ""
			projSide.mu.Unlock()
			return line, true
		}
	}
	return 0, false
}
