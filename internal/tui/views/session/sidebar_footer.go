package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rivo/uniseg"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// The sidebar footer (Requirements 22.59 and 22.60): the project directory
// shortened to the sidebar width, with `:<branch>` when it is a worktree listed
// by GET /api/worktree, and the version under it. A click on the directory row
// opens the Path_Menu. It sits in the last rows of the sidebar and stays in
// place while the sections scroll (RegisterSidebarFooter).

// footerMinSections is the number of rows the sidebar sections need: below it
// the footer shrinks to the directory row (Requirement 22.60).
const footerMinSections = 12

// EffFooterWorktrees loads GET /api/worktree for the project of the open
// session (arg: project_id).
const EffFooterWorktrees store.EffectKind = "sidebar_footer_worktrees"

// footerRefresh is how long a worktree list that does not hold the directory
// is trusted before it is read again.
const footerRefresh = 30 * time.Second

// ShortenPath shortens path for width cells: the home directory becomes `~`,
// and a path that is still too wide is cut from the left with `…`. The result
// is never wider than width and starts with `~` exactly when path is the home
// directory or below it and was not cut.
func ShortenPath(path, home string, width int) string {
	if width <= 0 {
		return ""
	}
	p := path
	if home != "" {
		h := strings.TrimRight(home, `/\`)
		switch {
		case h == "":
		case p == h:
			p = "~"
		case strings.HasPrefix(p, h+"/") || strings.HasPrefix(p, h+`\`):
			p = "~" + p[len(h):]
		}
	}
	if render.Width(p) <= width {
		return p
	}
	// Keep the tail: whole grapheme clusters from the end, one cell for `…`.
	var clusters []string
	g := uniseg.NewGraphemes(p)
	for g.Next() {
		clusters = append(clusters, g.Str())
	}
	room, tail := width-render.Width(render.Ellipsis), ""
	for i := len(clusters) - 1; i >= 0; i-- {
		w := render.Width(clusters[i])
		if w > room {
			break
		}
		room -= w
		tail = clusters[i] + tail
	}
	return render.Ellipsis + tail
}

// FooterLines returns the rows of the footer for a sidebar w cells wide: the
// directory row, and when rows is 2 the version row. The branch suffix is kept
// whole while the width allows one cell of path; the version is `dev` when it
// is empty. No row is wider than w.
func FooterLines(dir, home, branch, version string, w, rows int) []string {
	if w <= 0 || rows <= 0 {
		return nil
	}
	suffix := ""
	if branch != "" {
		suffix = ":" + branch
	}
	line := ""
	if room := w - render.Width(suffix); room >= 1 {
		line = ShortenPath(dir, home, room) + suffix
	} else {
		line = render.Truncate(ShortenPath(dir, home, w)+suffix, w)
	}
	out := []string{render.Truncate(line, w)}
	if rows >= 2 {
		out = append(out, render.Truncate(footerVersion(version), w))
	}
	return out
}

func footerVersion(v string) string {
	switch {
	case v == "":
		return "dev"
	case v[0] >= '0' && v[0] <= '9':
		return "v" + v
	}
	return v
}

// footerGeom is where the directory row was drawn in the last frame.
type footerGeom struct {
	id   string
	w, h int    // size of the sidebar
	line string // the painted directory row
	dir  string // absolute directory the Path_Menu acts on
}

var ft = struct {
	mu        sync.Mutex
	geo       footerGeom
	worktrees map[string][]api.Worktree // by project id
	tried     map[string]time.Time      // project id + directory -> last attempt
	inflight  map[string]bool
}{worktrees: map[string][]api.Worktree{}, tried: map[string]time.Time{}, inflight: map[string]bool{}}

// ResetSidebarFooter forgets the worktree lists the footer has read and the
// directories it has tried (tests, so one scene's branch does not show in the
// next).
func ResetSidebarFooter() {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	ft.worktrees = map[string][]api.Worktree{}
	ft.tried = map[string]time.Time{}
	ft.inflight = map[string]bool{}
}

// ResetSidebarState forgets everything the sidebar keeps in package state: the
// footer's worktree lists, the Projects section data and the click geometry.
// Register calls it, so each app instance starts clean; tests call it to end a
// scene.
func ResetSidebarState() {
	ResetSidebarFooter()
	projSide.mu.Lock()
	projSide.loaded, projSide.err, projSide.req = false, "", ""
	projSide.projects = nil
	projSide.sessions = map[string][]wire.SessionInfo{}
	projSide.sessErr = map[string]string{}
	projSide.expanded = map[string]bool{}
	projSide.asked = map[string]bool{}
	projSide.seeded = false
	projSide.cursor = -1
	projSide.mu.Unlock()
	clearSidebarGeom()
}

// footerWorktrees is the result of EffFooterWorktrees.
type footerWorktrees struct {
	Project string
	List    []api.Worktree
	Err     error
}

func init() {
	RegisterSidebarFooter(sidebarFooterRows)
	app.AddHitRegion("sidebar_footer", 20, footerClick)
	app.RegisterEffect(EffFooterWorktrees, func(ctx context.Context, r *app.Runner, e store.Effect) []any {
		proj := e.Args["project_id"]
		lister, ok := r.API.(interface {
			Worktrees(context.Context, string) ([]api.Worktree, error)
		})
		if !ok {
			return []any{footerWorktrees{Project: proj, Err: os.ErrInvalid}}
		}
		list, err := lister.Worktrees(ctx, proj)
		return []any{footerWorktrees{Project: proj, List: list, Err: err}}
	})
	app.RegisterMsgHandler("sidebar_footer_worktrees", 40, func(_ *app.Model, _ app.Env, msg any) (app.Outcome, bool) {
		v, ok := msg.(footerWorktrees)
		if !ok {
			return app.Outcome{}, false
		}
		ft.mu.Lock()
		delete(ft.inflight, v.Project)
		if v.Err == nil {
			ft.worktrees[v.Project] = v.List
		}
		ft.mu.Unlock()
		return app.Outcome{}, true
	})
	store.RegisterReducer("sidebar_footer_worktrees", func(s store.State, _ store.Msg) (store.State, []store.Effect) {
		if s.Route.Kind != store.RouteSession {
			return s, nil
		}
		proj, dir := footerTarget(s, s.Route.SessionID)
		if proj == "" || !footerNeedsFetch(proj, dir, time.Now()) {
			return s, nil
		}
		return s, []store.Effect{store.NewEffect(EffFooterWorktrees, "project_id", proj)}
	})
}

// footerTarget returns the project id and the directory the footer shows for
// session id: the session directory, or the project folder when it has none.
func footerTarget(s store.State, id string) (project, dir string) {
	if ss := s.Sessions[id]; ss != nil {
		project, dir = ss.Meta.ProjectID, ss.Meta.Directory
	}
	if dir == "" {
		for _, p := range s.Projects {
			if p.ID == project {
				dir = p.Path
			}
		}
	}
	return project, dir
}

// footerNeedsFetch decides whether to read the worktree list of project: when
// the directory was not tried yet, or the list lacks it and footerRefresh has
// passed. It marks the attempt, so one request is in flight at a time.
func footerNeedsFetch(project, dir string, now time.Time) bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if ft.inflight[project] {
		return false
	}
	key := project + "\x00" + dir
	last, tried := ft.tried[key]
	if tried && (footerBranchLocked(project, dir) != "" || now.Sub(last) < footerRefresh) {
		return false
	}
	ft.tried[key] = now
	ft.inflight[project] = true
	return true
}

// footerBranch returns the branch of dir when GET /api/worktree lists it for
// project.
func footerBranch(project, dir string) string {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return footerBranchLocked(project, dir)
}

func footerBranchLocked(project, dir string) string {
	if dir == "" {
		return ""
	}
	d := filepath.Clean(dir)
	for _, w := range ft.worktrees[project] {
		if filepath.Clean(w.Directory) == d {
			return w.Branch
		}
	}
	return ""
}

func sidebarFooterRows(v *View, env app.Env, id string, w, h int) []string {
	project, dir := footerTarget(env.State, id)
	if dir == "" || w < 8 {
		return nil
	}
	rows := 2
	if h-rows < footerMinSections {
		rows = 1
	}
	home, _ := os.UserHomeDir()
	lines := FooterLines(dir, home, footerBranch(project, dir), app.InstalledVersion, w, rows)
	p := screens.PainterWith(env.State.Theme.Mode, env.State.Theme.Colors)
	for i := 1; i < len(lines); i++ {
		lines[i] = p.Paint("text-weak", lines[i])
	}
	ft.mu.Lock()
	ft.geo = footerGeom{id: id, w: w, h: h, line: lines[0], dir: dir}
	ft.mu.Unlock()
	return lines
}

// footerClick opens the Path_Menu when the directory row of the footer is
// clicked (Requirement 22.60).
func footerClick(m *app.Model, env app.Env, _ app.Layout, ev dialogs.Mouse) (app.Outcome, bool) {
	v := lastView.Load()
	if v == nil || ev.Wheel != 0 || env.State.Route.Kind != store.RouteSession {
		return app.Outcome{}, false
	}
	ft.mu.Lock()
	g := ft.geo
	ft.mu.Unlock()
	id := routeID(env)
	if g.id != id || g.dir == "" {
		return app.Outcome{}, false
	}
	if !v.overlay && !v.sidebarDocked(env.State.Size.Width) {
		return app.Outcome{}, false
	}
	rows := v.sidebarFooter(env, id, g.w, g.h)
	at := -1
	for i, l := range rows {
		if l == g.line {
			at = i
		}
	}
	if at < 0 {
		return app.Outcome{}, false
	}
	ox, oy := m.RouteOrigin()
	x, y := ev.X-ox, ev.Y-oy
	if x < 0 || x >= g.w || y != g.h-len(rows)+at {
		return app.Outcome{}, false
	}
	return app.Outcome{Msgs: []any{store.DialogOpened{Dialog: dialogs.PathMenuState(g.dir)}}}, true
}
