// Package session is the Session_View of the terminal UI: header, scrollable
// timeline, inline permission and question prompts, composer, status strip,
// sidebar, toasts and the session actions. It matches the Web_App session
// screen by function and draws only through the store state it is given.
package session

import (
	"os"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Layout constants.
const (
	// SidebarMinCols is the terminal width from which the sidebar is docked.
	// Below it the sidebar is hidden and shown only as an overlay on request.
	SidebarMinCols = 100
	sidebarWidth   = 32
	maxComposer    = 6
	maxDockLines   = 14
	maxDiffLines   = 10
)

// Deps are the collaborators of the view.
type Deps struct {
	// Files saves the sidebar toggle and the prompt history; nil keeps them in memory.
	Files *statefiles.Store
	// Profile styles the timeline; the zero value loads the Bellu theme in dark
	// mode, or no color when NO_COLOR is set.
	Profile theme.Profile
}

// sessState is what the view keeps per session besides the store state.
type sessState struct {
	scroll     store.ScrollState
	expand     store.ExpandState
	layout     *timeline.Layout
	sig        string
	heights    map[string]int
	cache      *timeline.RenderCache
	rows       []timeline.Row
	viewport   int
	lastTotal  int
	selected   int // index in the ordered messages, -1 for none
	slowLoad   bool
	compacting bool
	extra      []timeline.Row
	interrupt  store.InterruptState
	intPending bool
	restore    string // prompt text to put back after a revert
	rename     string // title of the last rename attempt
	find       findState
	viewW      int    // width of the last timeline frame
	tlY, tlH   int    // first line and height of the timeline in the route body, for clicks
	jumpTo     string // message to scroll to when its row is laid out
	jumpAnchor string // Anchor to go to when the rows are laid out
	// jumpAction is `Go to error` or `Go to request` to run when the rows are
	// laid out and jumpAnchor is empty or missing (a toast button).
	jumpAction keys.Action
}

// View is the Session_View. It implements app.View, app.MessageView and
// app.MouseView.
type View struct {
	deps   Deps
	prof   theme.Profile
	files  *statefiles.Store
	per    map[string]*sessState
	hist   map[string]*composer.History
	prompt promptUI
	// permFull shows the permission prompt across the whole area (Requirement 20.27).
	permFull bool
	overlay  bool
	sbIdx    int
	mainX    int  // column where the main column starts (the sidebar and its rule come before)
	sbScroll int  // first sidebar line shown when the sidebar is taller than the area
	banner   bool // update banner dismissed for this run
	ui       *composerui.UI
	drafts   map[string]*composer.Drafts
	clk      draftClock
}

// draftClock gives the drafts the time of the last call into the view.
type draftClock struct{ t time.Time }

func (c *draftClock) Now() time.Time { return c.t }

var (
	_ app.View        = (*View)(nil)
	_ app.MessageView = (*View)(nil)
	_ app.MouseView   = (*View)(nil)
)

// New creates the view.
func New(d Deps) *View {
	v := &View{deps: d, prof: d.Profile, files: d.Files, per: map[string]*sessState{}, hist: map[string]*composer.History{},
		ui: composerui.New(composerui.OwnerSession), drafts: map[string]*composer.Drafts{}}
	if v.files == nil {
		v.files = statefiles.NewMemory()
	}
	if v.prof.Theme == nil && !v.prof.NoColor {
		if th, err := theme.Bellu(); err == nil {
			v.prof = theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
		} else {
			v.prof.NoColor = true
		}
	}
	if theme.NoColor(os.Getenv) {
		v.prof.NoColor = true
	}
	return v
}

// Register adds the view and its dialogs to the registry and returns the view.
func Register(reg *app.Registry, d Deps) *View {
	// The sidebar keeps its footer, Projects and geometry data in package
	// state; a new app instance starts without what the previous one read.
	ResetSidebarState()
	v := New(d)
	reg.Route(store.RouteSession, v)
	registerDialogs(reg, v)
	return v
}

func (v *View) sess(id string) *sessState {
	s := v.per[id]
	if s == nil {
		s = &sessState{scroll: store.ScrollState{Pinned: true}, heights: map[string]int{}, cache: timeline.NewRenderCache(0), selected: -1}
		v.per[id] = s
	}
	return s
}

func routeID(env app.Env) string { return env.State.Route.SessionID }

func (v *View) profile(env app.Env) theme.Profile {
	p := v.prof
	if c := env.State.Theme.Colors; c != nil && !p.NoColor {
		p.Theme = c
	}
	if env.State.Theme.Mode == "light" && p.Theme != nil {
		p.Mode = theme.Light
	}
	return p
}

// sidebarDocked reports whether the sidebar is drawn beside the timeline.
func (v *View) sidebarDocked(w int) bool { return w >= SidebarMinCols && v.files.SidebarVisible() }

// Render implements app.View.
func (v *View) Render(env app.Env, w, h int) []string {
	id := routeID(env)
	if w <= 0 || h <= 0 {
		return nil
	}
	if v.permFull {
		if a := v.active(env.State, id); a.perm != nil {
			return v.permissionFullscreen(env, id, *a.perm, w, h)
		}
		v.permFull = false
	}
	sbW := 0
	switch {
	case v.sidebarDocked(w):
		sbW = SidebarWidth(env, w)
	case v.overlay:
		sbW = min(SidebarWidth(env, w)+4, w-1)
	}
	mw := w
	if sbW > 0 {
		mw = w - sbW - 1
	}
	if mw < 1 {
		mw = 1
	}
	v.mainX = 0
	if sbW > 0 {
		v.mainX = sbW + 1
	}
	main := v.renderMain(env, id, mw, h)
	if sbW == 0 {
		clearSidebarGeom()
		return main
	}
	sb := v.renderSidebar(env, id, sbW, h)
	out := make([]string, h)
	edge := sidebarEdge(env)
	for i := range out {
		l, r := "", ""
		if i < len(sb) {
			l = sb[i]
		}
		if i < len(main) {
			r = main[i]
		}
		out[i] = padRight(l, sbW) + edge + r
	}
	return out
}

func padRight(s string, w int) string {
	s = render.Truncate(s, w)
	if n := render.Width(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// renderMain draws header, timeline, prompt dock, composer and status strip.
func (v *View) renderMain(env app.Env, id string, w, h int) []string {
	st := env.State
	ss := st.Sessions[id]
	var top, bottom []string
	top = append(top, v.header(env, id, w))
	if b := v.updateBanner(env, w); b != "" {
		top = append(top, b)
	}
	dock := v.promptDock(env, id, w)
	bottom = append(bottom, dock...)
	if hint := v.hintLine(env, id, w); hint != "" {
		bottom = append(bottom, hint)
	}
	if s := v.per[id]; s != nil && s.find.Open {
		bottom = append(bottom, v.findBar(env, s, w))
	}
	bottom = append(bottom, v.extraComposerRows(env, id, w)...)
	bottom = append(bottom, v.composerLines(env, id, w)...)
	if f := composerui.Footer(env.State, id, w, composerui.NewPainter(v.profile(env))); f != "" {
		bottom = append(bottom, f) // agent, model, variant, context (Requirement 21.49)
	}
	bottom = append(bottom, v.statusStrip(env, id, w), v.footerHints(env, w))
	th := h - len(top) - len(bottom)
	for th < 1 && len(dock) > 0 && len(bottom) > 3 {
		// Small terminals: drop dock lines before the timeline disappears.
		bottom = bottom[1:]
		th = h - len(top) - len(bottom)
	}
	var body []string
	s := v.sess(id)
	s.tlY, s.tlH = len(top), 0
	if th > 0 {
		if right, cols := v.bodyColumns(env, id, w, th); right > 0 {
			body = withColumns(v.renderTimeline(env, id, ss, w-right, th), cols, w, right, th)
		} else {
			body = v.renderTimeline(env, id, ss, w, th)
		}
		s.tlH = th
	}
	out := append(append(top, body...), bottom...)
	if len(out) > h {
		out = out[len(out)-h:]
	}
	for i := range out {
		out[i] = render.Truncate(out[i], w)
	}
	return out
}

func (v *View) updateBanner(env app.Env, w int) string {
	u := env.State.Update
	if u == nil || v.banner {
		return ""
	}
	return render.Truncate("⬆ Update available: "+u.Version+"  (alt+d dismiss)", w)
}

// header is "title · project · agent · model · NN%" with the title truncated
// first (Requirement 9.21).
func (v *View) header(env app.Env, id string, w int) string {
	st := env.State
	title, project, agent, model := "New session", "", st.ActiveAgent, ""
	ss := st.Sessions[id]
	if ss != nil {
		if t := strings.TrimSpace(ss.Meta.Title); t != "" {
			title = t
		}
		if ss.Meta.Agent != "" && st.ActiveAgent == "" {
			agent = ss.Meta.Agent
		}
		project = projectName(st, ss.Meta.ProjectID, ss.Meta.Directory)
		ref := st.Selection.Model
		if ss.Meta.Model != nil && ref == (wire.ModelRef{}) {
			ref = *ss.Meta.Model
		}
		model = modelName(st, ref.ProviderID, ref.ModelID)
	}
	if ss == nil || strings.TrimSpace(ss.Meta.Title) == "" {
		for _, x := range st.SessionList {
			if x.ID == id && strings.TrimSpace(x.Title) != "" {
				title = x.Title
			}
		}
	}
	if ss == nil {
		model = modelName(st, st.Selection.Model.ProviderID, st.Selection.Model.ModelID)
	}
	ctx := store.StatusStripOf(st, id).ContextText()
	var rest []string
	for _, p := range []string{project, agent, model, ctx} {
		if p != "" {
			rest = append(rest, p)
		}
	}
	tail := ""
	if len(rest) > 0 {
		tail = " · " + strings.Join(rest, " · ")
	}
	budget := w - render.Width(tail)
	if budget < 4 {
		// Not even room for a short title: keep the title and drop the tail.
		return render.Truncate(title, w)
	}
	return render.Truncate(title, budget) + tail
}

func projectName(st store.State, projectID, dir string) string {
	for _, p := range st.Projects {
		if p.ID == projectID && p.Name != "" {
			return p.Name
		}
	}
	dir = strings.TrimRight(dir, "/\\")
	if i := strings.LastIndexAny(dir, "/\\"); i >= 0 {
		return dir[i+1:]
	}
	return dir
}

func modelName(st store.State, provider, model string) string {
	if model == "" {
		return ""
	}
	for _, m := range st.Models.Models {
		if m.ProviderID == provider && m.ModelID == model && m.Name != "" {
			return m.Name
		}
	}
	return model
}

// statusStrip shows agent state, connection state and context percentage
// (Requirement 13.1, 13.2).
func (v *View) statusStrip(env app.Env, id string, w int) string {
	s := store.StatusStripOf(env.State, id)
	text := s.String()
	if n := env.State.PendingCount(id); n > 0 {
		text += " · " + pendingBadge(n)
	}
	switch s.Agent {
	case "error":
		text = v.profile(env).Paint(theme.RoleError, text)
	}
	return render.Truncate(text, w)
}

func pendingBadge(n int) string {
	if n == 1 {
		return "● 1 pending"
	}
	return "● " + itoa(n) + " pending"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// footerHints lists the main shortcuts from the resolved keys.
func (v *View) footerHints(env app.Env, w int) string {
	var parts []string
	add := func(a keys.Action, label string) {
		if k := env.Keys.Display(a); k != "" {
			parts = append(parts, k+" "+label)
		}
	}
	add(keys.ActSubmit, "send")
	add(keys.ActInterrupt, "interrupt")
	add(keys.ActPalette, "commands")
	add(keys.ActSidebar, "sidebar")
	add(keys.ActHelp, "help")
	return render.Truncate(strings.Join(parts, "  "), w)
}

// hintLine shows the interrupt indicator and the selected message.
func (v *View) hintLine(env app.Env, id string, w int) string {
	s := v.per[id]
	if s == nil {
		return ""
	}
	if s.intPending && !env.State.Busy(id) {
		s.intPending, s.interrupt = false, store.InterruptState{}
	}
	if s.intPending {
		if s.interrupt.Armed && env.Now.UnixMilli()-s.interrupt.At <= store.InterruptWindowMS {
			return render.Truncate("⏸ Interrupting… press "+env.Keys.Display(keys.ActInterrupt)+" again to confirm", w)
		}
		return render.Truncate("⏸ Interrupting…", w)
	}
	if ss := env.State.Sessions[id]; ss != nil && s.selected >= 0 {
		if ms := ss.OrderedMessages(); s.selected < len(ms) {
			m := ms[s.selected]
			return render.Truncate("▸ "+m.Meta.Role+": "+snippet(m)+"  (alt+enter actions)", w)
		}
	}
	return ""
}

func snippet(m *store.MessageState) string {
	for _, p := range m.Parts {
		if t := strings.TrimSpace(p.Part.Text()); t != "" {
			return strings.ReplaceAll(t, "\n", " ")
		}
	}
	return "(no text)"
}

// composerLines draws the popup of the Composer (when open) and the prompt
// editor with a cursor, at most maxComposer rows.
func (v *View) composerLines(env app.Env, id string, w int) []string {
	in := v.input(env)
	if in == nil {
		return []string{"> "}
	}
	popup := v.ui.Rows(w, composerui.MaxRows)
	text := in.Display()
	dim := func(s string) string {
		if env.LeaderPending {
			return render.Dim(s) // a pending leader dims the prompt (Requirement 6.3)
		}
		return s
	}
	if text == "" {
		return append(popup, dim(render.Truncate("> Type a message, / for commands, ! for shell", w)))
	}
	line, col := in.DisplayCursor()
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if i == line {
			g := []rune(l)
			if col > len(g) {
				col = len(g)
			}
			l = string(g[:col]) + "▏" + string(g[col:])
		}
		lines[i] = l
	}
	start := 0
	if len(lines) > maxComposer {
		start = line - maxComposer + 1
		if start < 0 {
			start = 0
		}
		lines = lines[start : start+maxComposer]
	}
	out := make([]string, len(popup), len(popup)+len(lines))
	copy(out, popup)
	for i, l := range lines {
		pre := "  "
		if start+i == 0 {
			pre = "> "
		}
		out = append(out, dim(render.Truncate(pre+l, w)))
	}
	return out
}

// input returns the Composer of the root with its chips. An Env built without
// one gets a chip-less view of its buffer.
func (v *View) input(env app.Env) *composer.Input {
	if env.Input != nil {
		return env.Input
	}
	if env.Composer != nil {
		return composer.InputOver(env.Composer)
	}
	return nil
}

// now returns the wall clock used for spinners.
