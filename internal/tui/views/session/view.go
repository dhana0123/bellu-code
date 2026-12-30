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
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

// Layout constants.
const (
	// SidebarMinCols is the width of the session area from which the sidebar is
	// docked: more than 120 columns once the vertical tabs are taken off
	// (Requirement 8.13). At 120 or less it opens as a side pane on request.
	SidebarMinCols = 121
	sidebarWidth   = 42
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
	tlX        int    // padding left of the timeline, for clicks
	jumpY      int    // row of the jump control under the timeline, -1 when absent
	jumpX0     int    // first column of the jump control in the main column
	jumpX1     int    // column after the jump control
	jumpTo     string // message to scroll to when its row is laid out
	jumpAnchor string // Anchor to go to when the rows are laid out
	// jumpAction is `Go to error` or `Go to request` to run when the rows are
	// laid out and jumpAnchor is empty or missing (a toast button).
	jumpAction keys.Action
}

// View is the Session_View. It implements app.View, app.MessageView and
// app.MouseView.
type View struct {
	homeSide bool // the sidebar is shown beside the Home view
	deps     Deps
	prof     theme.Profile
	files    *statefiles.Store
	per      map[string]*sessState
	hist     map[string]*composer.History
	prompt   promptUI
	// permFull shows the permission prompt across the whole area (Requirement 20.27).
	permFull bool
	overlay  bool // the side pane of an area of 120 columns or less
	areaW    int  // width of the session area of the last frame
	sbIdx    int
	mainX    int // column where the main column starts (the sidebar and its rule come before)
	sbScroll int // first sidebar line shown when the sidebar is taller than the area
	// chipLine is the line of the Composer chip row inside composerLines, and
	// chipY and chipX where the last frame drew it in the route body.
	chipLine     int
	chipY, chipX int
	navHits      []navHit // clickable navigation rows of the last drawn sidebar
	// sidebarShown is whether the last frame drew the sidebar; menuX and menuY
	// are the cell of the ☰ button of the title row, menuY -1 when none.
	sidebarShown bool
	menuX, menuY int
	chips        []composerui.Chip
	ui           *composerui.UI
	drafts       map[string]*composer.Drafts
	clk          draftClock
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
	app.SetHomeSidebar(v)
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

// isSubagent reports whether the session is a subagent session.
func isSubagent(st store.State, id string) bool {
	if ss := st.Sessions[id]; ss != nil && ss.Meta.ParentID != "" {
		return true
	}
	for _, x := range st.SessionList {
		if x.ID == id {
			return x.ParentID != ""
		}
	}
	return false
}

// sidebarDocked reports whether the sidebar is drawn beside the timeline: the
// session area (the width minus the vertical tabs) is more than 120 columns,
// the user did not hide it, and the session is not a subagent session
// (Requirements 8.13, 8.15). w is the width of that area.
func (v *View) sidebarDocked(env app.Env, id string, w int) bool {
	return w >= SidebarMinCols && !v.files.SidebarHidden() && !isSubagent(env.State, id)
}

// area is the width of the session area: the one of the last frame, else the
// terminal width.
func (v *View) area(env app.Env) int {
	if v.areaW > 0 {
		return v.areaW
	}
	return env.State.Size.Width
}

// sidebarWidthFor is the width of the sidebar drawn beside the timeline in a
// session area w columns wide, or 0 when there is none.
func (v *View) sidebarWidthFor(env app.Env, id string, w int) int {
	switch {
	case isSubagent(env.State, id):
		return 0
	case v.sidebarDocked(env, id, w):
		return SidebarWidth(env, w)
	case v.overlay:
		return min(SidebarWidth(env, w), w-1)
	}
	return 0
}

// Render implements app.View.
func (v *View) Render(env app.Env, w, h int) []string {
	id := routeID(env)
	if w <= 0 || h <= 0 {
		return nil
	}
	v.areaW = w
	if v.permFull {
		if a := v.active(env.State, id); a.perm != nil {
			return v.permissionFullscreen(env, id, *a.perm, w, h)
		}
		v.permFull = false
	}
	sbW := v.sidebarWidthFor(env, id, w)
	v.sidebarShown = sbW > 0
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

// timelinePad is the padding of the Timeline on each side: 2 columns, 1 below
// 44 columns (Requirement 8.5).
func timelinePad(w int) int {
	if w < 44 {
		return 1
	}
	return 2
}

// maxColumn is the widest the Timeline and Composer column gets.
const maxColumn = 100

// columnPad is the margin on each side of the centered column of an area w
// cells wide: the Timeline padding, or more so the column is at most maxColumn.
func columnPad(w int) int {
	pad := timelinePad(w)
	if w-2*pad > maxColumn {
		pad = (w - maxColumn) / 2
	}
	if w-2*pad < 1 {
		return 0
	}
	return pad
}

// renderMain draws the timeline, the row under it, the prompt dock, the
// composer and the Prompt_Footer. The session has no header line and no update
// banner row (Requirements 8.1, 8.2).
func (v *View) renderMain(env app.Env, id string, w, h int) []string {
	st := env.State
	ss := st.Sessions[id]
	// The Timeline and the Composer share one centered column.
	pad := columnPad(w)
	cw := max(w-2*pad, 1)
	margin := strings.Repeat(" ", pad)
	var bottom []string
	push := func(ls ...string) {
		for _, l := range ls {
			bottom = append(bottom, margin+l)
		}
	}
	if h >= 16 {
		push("") // a blank row between the Timeline and the prompt area
	}
	dock := v.promptDock(env, id, cw)
	push(dock...)
	if hint := v.hintLine(env, id, cw); hint != "" {
		push(hint)
	}
	if s := v.per[id]; s != nil && s.find.Open {
		push(v.findBar(env, s, cw))
	}
	push(v.extraComposerRows(env, id, cw)...)
	compStart := len(bottom)
	push(v.composerLines(env, id, cw)...)
	if pf := v.promptFooter(env, id, cw); pf != "" {
		push(pf)
	}
	// One row under the Timeline holds the loading text or the jump control.
	rowBelow := 0
	if h-len(bottom) >= 3 {
		rowBelow = 1
	}
	var hdr []string
	if h >= 12 && env.State.Prefs.Bool(prefs.KeySessionHeader) {
		hdr = v.headerLines(env, id, cw)
	}
	th := h - len(bottom) - rowBelow - len(hdr)
	for th < 1 && len(dock) > 0 && len(bottom) > 3 {
		// Small terminals: drop dock lines before the timeline disappears.
		bottom = bottom[1:]
		th = h - len(bottom) - rowBelow - len(hdr)
	}
	var body []string
	for _, l := range hdr {
		body = append(body, margin+l)
	}
	v.menuY = -1
	if len(hdr) > 0 && !v.sidebarShown {
		v.menuY, v.menuX = 0, v.mainX+pad+cw-1
	}
	s := v.sess(id)
	s.tlY, s.tlH, s.tlX, s.jumpY = len(hdr), 0, 0, -1
	if th > 0 {
		tw := cw
		s.tlX = pad
		var tl []string
		if right, cols := v.bodyColumns(env, id, tw, th); right > 0 {
			tl = withColumns(v.renderTimeline(env, id, ss, tw-right, th), cols, tw, right, th)
		} else {
			tl = v.renderTimeline(env, id, ss, tw, th)
		}
		for _, l := range tl {
			body = append(body, margin+l)
		}
		s.tlH = th
		if rowBelow == 1 {
			body = append(body, v.belowTimeline(env, id, s, ss, w, pad, th+len(hdr)))
		}
	}
	out := append(body, bottom...)
	cut := 0
	if len(out) > h {
		cut = len(out) - h
		out = out[cut:]
	}
	v.chipY, v.chipX = -1, v.mainX+pad+2
	if v.chipLine >= 0 {
		v.chipY = len(body) + compStart + v.chipLine - cut
	}
	for i := range out {
		out[i] = render.Truncate(out[i], w)
	}
	return out
}

// JumpText is the jump-to-bottom control under the Timeline.
const JumpText = "Jump to latest ↓"

// HistoryText is shown under the Timeline while the session history loads.
const HistoryText = "Loading session history…"

// belowTimeline draws the row under the Timeline (Requirement 8.6): the loading
// text while the history loads, else the jump-to-bottom control while the
// Timeline is scrolled away from the end. It records where the control is for
// the mouse.
func (v *View) belowTimeline(env app.Env, id string, s *sessState, ss *store.SessionState, w, pad, th int) string {
	paint := composerui.NewPainter(v.profile(env))
	loading := ss == nil || ss.Loading == store.LoadLoading || ss.Loading == store.LoadNone
	if loading && (ss == nil || len(ss.Messages) == 0) {
		txt := HistoryText
		x := max(w-pad-render.Width(txt), 0)
		return strings.Repeat(" ", x) + paint("text-weak", txt)
	}
	if s.scroll.Pinned {
		return ""
	}
	txt := JumpText
	if s.scroll.NewBelow {
		txt = "↓ New content below  " + JumpText
	}
	x := max(w-pad-render.Width(txt), 0)
	s.jumpY, s.jumpX0, s.jumpX1 = th, x, x+render.Width(txt)
	return strings.Repeat(" ", x) + paint("primary", txt)
}

// agentLine is the agent, model and variant line under the prompt. The context
// usage is in the Prompt_Footer, not here.
func (v *View) agentLine(env app.Env, id string, w int) string {
	f := composerui.FooterOf(env.State, id)
	f.Context = ""
	return f.Line(w, composerui.NewPainter(v.profile(env)))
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

// hintLine shows the selected message. The interrupt wording is in the
// Prompt_Footer; there is no "Interrupting" row (Requirement 8.8).
func (v *View) hintLine(env app.Env, id string, w int) string {
	s := v.per[id]
	if s == nil {
		return ""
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

// composerLines draws the popup of the Composer (when open) and the Composer
// box: a rounded border around the text and the chip row with the attach
// mark, the agent chip and the model chip. The box has no background fill. It
// records the chip row for mouse clicks (v.chipLine, v.chips).
func (v *View) composerLines(env app.Env, id string, w int) []string {
	paint := composerui.NewPainter(v.profile(env))
	in := v.input(env)
	dim := func(s string) string {
		if env.LeaderPending {
			return render.Dim(s) // a pending leader dims the prompt (Requirement 6.3)
		}
		return s
	}
	var popup []string
	if in != nil {
		popup = v.ui.PopupRows(w, composerui.MaxRows, v.profile(env))
	}
	v.chipLine, v.chips = -1, nil
	if w < 20 {
		return append(popup, "> ")
	}
	tw := max(w-4, 1)
	var rows []string
	text := ""
	if in != nil {
		text = in.Display()
	}
	if text == "" {
		ph := composerui.Placeholder
		if ss := env.State.Sessions[id]; ss != nil && len(ss.Messages) > 0 {
			ph = "Send a follow-up…"
		}
		rows = append(rows, dim(paint("primary", "▏")+paint("text-weak", render.Truncate(ph, tw-1))))
	} else {
		line, col := in.DisplayCursor()
		lines := strings.Split(text, "\n")
		ss, se, sel := in.DisplaySelection()
		offs := composerui.LineOffsets(lines)
		for i, l := range lines {
			if sel {
				lines[i] = dim(composerui.SelectedLine(l, offs[i], ss, se, tw))
				continue
			}
			if i == line {
				g := []rune(l)
				col = min(col, len(g))
				l = render.Truncate(string(g[:col])+"▏"+string(g[col:]), tw)
				l = strings.Replace(l, "▏", paint("primary", "▏"), 1)
			}
			lines[i] = dim(render.Truncate(l, tw))
		}
		start := 0
		if len(lines) > maxComposer {
			start = max(line-maxComposer+1, 0)
			lines = lines[start : start+maxComposer]
		}
		rows = lines
	}
	chipRow, chips := composerui.ChipRow(env.State, id, tw, paint)
	box, at := composerui.BoxFill(rows, chipRow, w, paint, render.TokenBGSGR(v.profile(env), "surface-raised-base"))
	v.chipLine, v.chips = len(popup)+at, chips
	return append(popup, box...)
}

// headerLines is the session title row and a blank row: `# <title>` on the
// left and the token count, context percent and cost on the right.
func (v *View) headerLines(env app.Env, id string, w int) []string {
	ss := env.State.Sessions[id]
	if ss == nil || w < 20 {
		return nil
	}
	paint := composerui.NewPainter(v.profile(env))
	title := ss.Meta.Title
	if title == "" {
		title = "New session"
	}
	right := ""
	if tok := ss.Meta.TokensInput + ss.Meta.TokensOutput; tok > 0 {
		right = thousands(int64(tok)) + "  "
	}
	if ctx := store.StatusStripOf(env.State, id).ContextText(); !strings.HasPrefix(ctx, "--") {
		right += ctx
	}
	if ss.Meta.Cost > 0 {
		right += " (" + money(ss.Meta.Cost) + ")"
	}
	// A sidebar button at the right edge: ☰ opens the sidebar, ✕ is drawn in
	// the sidebar itself while it shows.
	if !v.sidebarShown {
		right += "   ☰"
	}
	rw := render.Width(right)
	left := render.Truncate("# "+title, max(w-rw-2, 1))
	gap := max(w-render.Width(left)-rw, 1)
	return []string{"\x1b[1m" + left + "\x1b[22m" + strings.Repeat(" ", gap) + paint("text-weak", right), ""}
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
