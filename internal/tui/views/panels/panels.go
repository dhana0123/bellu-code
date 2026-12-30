// Package panels holds the Session_View panels of the Bellu terminal UI: changed
// files and diffs, file tree and viewer, context and token statistics,
// background tasks, queued prompts, worktrees, schedules, artifacts and the
// terminal (Requirement 10.5 to 10.7).
//
// Each panel is a dialogs.Dialog that the app opens on top of the Session_View
// from the command palette or its shortcut. A dialog owns the keys while it is
// open and touches neither the Composer nor the Timeline, so closing it with
// the cancel key returns focus to the Composer with its content and the
// Timeline scroll position unchanged (Requirement 10.12). A failed Core request
// shows an error that names the panel with a retry key and keeps the data that
// is already shown (Requirement 10.11).
//
// The package does not import the app: the app registers the factories and runs
// the load effects (internal/tui/app/panel_effects.go).
package panels

import (
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Dialog kinds of the panels.
const (
	KindChanges   store.DialogKind = "panel.changes"
	KindFiles     store.DialogKind = "panel.files"
	KindContext   store.DialogKind = "panel.context"
	KindTasks     store.DialogKind = "panel.tasks"
	KindQueue     store.DialogKind = "panel.queue"
	KindWorktrees store.DialogKind = "panel.worktrees"
	KindSchedules store.DialogKind = "panel.schedules"
	KindArtifacts store.DialogKind = "panel.artifacts"
	KindTerminal  store.DialogKind = "panel.terminal"
)

// AllKinds lists the panel kinds in display order.
func AllKinds() []store.DialogKind {
	return []store.DialogKind{KindChanges, KindFiles, KindContext, KindTasks, KindQueue,
		KindWorktrees, KindSchedules, KindArtifacts, KindTerminal}
}

// Effect kinds the panels ask the app to run. Args per kind are listed beside
// each; the app registers a handler for each in Runner.Custom.
const (
	EffLoad       store.EffectKind = "panel_load"        // panel, session_id, project_id, req
	EffTermAttach store.EffectKind = "panel_term_attach" // term_id, session_id, cols, rows
	EffTermRead   store.EffectKind = "panel_term_read"   // term_id
	EffTermWrite  store.EffectKind = "panel_term_write"  // term_id, data
	EffTermResize store.EffectKind = "panel_term_resize" // term_id, cols, rows
	EffTermClose  store.EffectKind = "panel_term_close"  // term_id
)

// Loaded is the answer of an EffLoad. Data depends on the panel and request:
// []wire.FileChange (changes), api.TreeListing and api.FileContent (files),
// ContextData, TasksData, []api.InboxItem, []api.Worktree, []api.Schedule,
// []api.Artifact and api.ArtifactPreview.
type Loaded struct {
	dialogs.Msg
	Panel     store.DialogKind
	SessionID string
	Req       string
	Data      any
}

// Failed reports a failed EffLoad. Err is the Core error text.
type Failed struct {
	dialogs.Msg
	Panel     store.DialogKind
	SessionID string
	Req       string
	Err       string
	// Request names the failed request as `METHOD path status`, empty when the
	// error carries none (Requirement 21.114).
	Request string
}

// emitter collects what a dialog asks the app to do.
type emitter struct{ em dialogs.Emission }

func (e *emitter) effect(kind store.EffectKind, kv ...string) {
	e.em.Effects = append(e.em.Effects, store.NewEffect(kind, kv...))
}

// Drain implements dialogs.Emitter.
func (e *emitter) Drain() dialogs.Emission {
	out := e.em
	e.em = dialogs.Emission{}
	return out
}

const (
	reverse = "\x1b[7m"
	reset   = "\x1b[0m"
)

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = render.Truncate(s, w)
	if n := render.Width(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// row is one line of a panel body.
type row struct {
	text string
	data any
}

// viewer is the detail view of a panel (a diff, a file, an artifact). Its lines
// depend on the width, so they are produced at render time.
type viewer struct {
	title string
	lines func(w int) []string
	top   int
}

// Panel is the dialog behind every panel except the terminal. The concrete
// panels differ in what they request, how they turn the answer into rows and
// what Enter does.
type Panel struct {
	emitter
	kind    store.DialogKind
	name    string // "Changes", used in the error text
	session string
	project string
	prof    theme.Profile
	// diffWrap wraps long lines of the diff the panel shows (Requirement 21.123).
	diffWrap bool

	want    string // the request whose answer is awaited or shown
	listReq string // the last request that built the rows, restored when a detail view closes
	loading bool
	loaded  bool
	err     string // error line, "" when the last request succeeded
	errReq  string
	what    string // what the want request loads, for the error text

	head   []string // fixed lines above the rows
	rows   []row
	empty  string // shown when the panel loaded with no rows
	plain  bool   // no cursor: the body only scrolls
	cursor int
	top    int
	view   *viewer
	hint   string

	apply func(p *Panel, req string, data any) // turns an answer into rows or a viewer
	enter func(p *Panel, r row)                // Enter on a row
	back  func(p *Panel) bool                  // Left or Backspace outside the viewer; true when handled
}

var (
	_ dialogs.Dialog       = (*Panel)(nil)
	_ dialogs.Emitter      = (*Panel)(nil)
	_ dialogs.Updater      = (*Panel)(nil)
	_ dialogs.MouseHandler = (*Panel)(nil)
)

// Kind returns the dialog kind of the panel.
func (p *Panel) Kind() store.DialogKind { return p.kind }

// Error returns the error line, "" when none.
func (p *Panel) Error() string { return p.err }

// Loading reports whether a request is out.
func (p *Panel) Loading() bool { return p.loading }

// Rows returns the text of the body rows, for tests.
func (p *Panel) Rows() []string {
	out := make([]string, len(p.rows))
	for i, r := range p.rows {
		out[i] = r.text
	}
	return out
}

// Detail reports whether a detail view is open.
func (p *Panel) Detail() bool { return p.view != nil }

func newPanel(kind store.DialogKind, name, session string, prof theme.Profile) *Panel {
	return &Panel{kind: kind, name: name, session: session, prof: prof,
		hint: "up/down move  enter open  left back  r reload  esc close"}
}

// request asks the app to load req. The previous rows stay until the answer
// arrives (Requirement 10.11).
func (p *Panel) request(req, what string) {
	p.want, p.what, p.loading = req, what, true
	if !strings.HasPrefix(req, "file:") && !strings.HasPrefix(req, "preview:") {
		p.listReq = req
	}
	p.effect(EffLoad, "panel", string(p.kind), "session_id", p.session, "project_id", p.project, "req", req)
}

// SetDiffWrap sets the diff_wrap preference for the diff the panel shows.
func (p *Panel) SetDiffWrap(on bool) { p.diffWrap = on }

// Update implements dialogs.Updater.
func (p *Panel) Update(msg any) dialogs.Result {
	switch v := msg.(type) {
	case Loaded:
		if v.Panel != p.kind || v.SessionID != p.session || v.Req != p.want {
			return dialogs.Result{}
		}
		p.loading, p.loaded, p.err = false, true, ""
		p.apply(p, v.Req, v.Data)
		p.clamp()
	case Failed:
		if v.Panel != p.kind || v.SessionID != p.session || v.Req != p.want {
			return dialogs.Result{}
		}
		p.loading = false
		p.errReq = v.Req
		p.err = fmt.Sprintf("%s panel: could not load %s: %s", p.name, p.what, v.Err)
	}
	return dialogs.Result{}
}

func (p *Panel) clamp() {
	if p.cursor >= len(p.rows) {
		p.cursor = len(p.rows) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
}

func (p *Panel) reload() {
	req := p.want
	if p.err != "" && p.errReq != "" {
		req = p.errReq
	}
	if req == "" {
		return
	}
	p.err = ""
	p.request(req, p.what)
}

// Key implements dialogs.Dialog.
func (p *Panel) Key(k dialogs.Key) dialogs.Result {
	switch {
	case k.Cancel():
		return dialogs.Result{Done: true}
	case k.Is("r"), k.Is("ctrl+r"):
		p.reload()
		return dialogs.Result{}
	case k.Is("up"):
		p.move(-1)
	case k.Is("down"):
		p.move(1)
	case k.Is("pgup"):
		p.move(-8)
	case k.Is("pgdn"):
		p.move(8)
	case k.Is("home"):
		p.move(-1 << 20)
	case k.Is("end"):
		p.move(1 << 20)
	case k.Is("enter"):
		if p.view == nil && p.enter != nil && p.cursor < len(p.rows) && !p.plain {
			p.enter(p, p.rows[p.cursor])
		}
	case k.Is("left"), k.Is("backspace"):
		switch {
		case p.view != nil:
			p.view = nil
			if p.listReq != "" {
				p.want, p.err, p.loading = p.listReq, "", false
			}
		case p.back != nil:
			p.back(p)
		}
	}
	return dialogs.Result{}
}

// Mouse implements dialogs.MouseHandler: the wheel scrolls.
func (p *Panel) Mouse(m dialogs.Mouse) dialogs.Result {
	p.move(3 * m.Wheel)
	return dialogs.Result{}
}

func (p *Panel) move(d int) {
	if p.view != nil {
		p.view.top += d
		if p.view.top < 0 {
			p.view.top = 0
		}
		return
	}
	if p.plain {
		p.top += d
		if p.top < 0 {
			p.top = 0
		}
		return
	}
	p.cursor += d
	p.clamp()
}

// Render implements dialogs.Dialog.
func (p *Panel) Render(w, h int) []string {
	title := p.name
	if p.view != nil && p.view.title != "" {
		title += ": " + p.view.title
	}
	if p.loading {
		title += "  (loading…)"
	}
	out := []string{fit(title, w)}
	if p.err != "" {
		lines := render.Wrap("! "+p.err, w)
		if len(lines) > 3 {
			lines = lines[:3]
		}
		lines = append(lines, "  Press r to retry.")
		for _, l := range lines {
			out = append(out, fit(l, w))
		}
	}
	room := h - len(out) - 1
	if room < 1 {
		room = 1
	}
	var body []string
	switch {
	case p.view != nil:
		all := p.view.lines(w)
		if max := len(all) - room; p.view.top > max {
			p.view.top = max
		}
		if p.view.top < 0 {
			p.view.top = 0
		}
		body = all[p.view.top:min(len(all), p.view.top+room)]
	case !p.loaded && p.err == "":
		body = []string{"  Loading…"}
	default:
		body = p.listBody(w, room)
	}
	for _, l := range body {
		out = append(out, fit(l, w))
	}
	for len(out) < h-1 {
		out = append(out, "")
	}
	hint := p.hint
	if p.view != nil {
		hint = "up/down scroll  left back  esc close"
	}
	out = append(out, fit(hint, w))
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// listBody draws the fixed head and the rows that fit in room lines.
func (p *Panel) listBody(w, room int) []string {
	var lines []string
	lines = append(lines, p.head...)
	if p.loaded && len(p.rows) == 0 && p.empty != "" {
		lines = append(lines, p.empty)
	}
	headN := len(lines)
	rows := p.rows
	if p.plain {
		all := append(lines, rowTexts(rows)...)
		if max := len(all) - room; p.top > max {
			p.top = max
		}
		if p.top < 0 {
			p.top = 0
		}
		return all[p.top:min(len(all), p.top+room)]
	}
	avail := room - headN
	if avail < 1 {
		avail = 1
	}
	if p.cursor < p.top {
		p.top = p.cursor
	}
	if p.cursor >= p.top+avail {
		p.top = p.cursor - avail + 1
	}
	for i := p.top; i < len(rows) && i < p.top+avail; i++ {
		if i == p.cursor {
			lines = append(lines, reverse+fit(rows[i].text, w)+reset)
		} else {
			lines = append(lines, rows[i].text)
		}
	}
	return lines
}

func rowTexts(rs []row) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.text
	}
	return out
}
