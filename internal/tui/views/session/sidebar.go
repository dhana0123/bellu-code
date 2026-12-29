package session

import (
	"fmt"
	"os"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
)

// navItem is one clickable row of the sidebar navigation.
type navItem struct {
	icon, text string
	action     keys.Action
	sub        bool // indented under the row above
	key        bool // shows the shortcut of the action
}

// sidebarNav is the navigation of the Web_App sidebar.
var sidebarNav = []navItem{
	{icon: "⊕", text: "New session", action: keys.ActSessionNew, key: true},
	{icon: "◇", text: "Security", action: keys.ActGoFindings},
	{icon: "⌕", text: "Scanners", action: keys.ActGoScanners, sub: true, key: true},
	{icon: "▤", text: "BOM", action: keys.ActGoBOM, sub: true, key: true},
	{icon: "!", text: "Findings", action: keys.ActGoFindings, key: true},
	{icon: "≡", text: "Customize", action: keys.ActGoCustomize, key: true},
}

// navHit is a clickable sidebar row and the action it runs.
type navHit struct {
	line   int
	action keys.Action
}

// renderSidebar draws the sidebar as the Web_App does: the navigation with a
// close button, then the registered sections (pinned sessions, projects with
// their sessions, MCP) and the todos, as far as the height allows. The
// session context and usage are in the title row of the Timeline.
func (v *View) renderSidebar(env app.Env, id string, w, h int) []string {
	// Registered footer rows stay at the bottom while the sections scroll above
	// them (Requirement 22.59).
	footer := v.sidebarFooter(env, id, w, h)
	keyHints := sidebarKeyHints(env, w, h-len(footer))
	h -= len(footer) + len(keyHints)
	v.navHits = v.navHits[:0]
	var lines []string
	for i, it := range sidebarNav {
		lead := ""
		if it.sub {
			lead = "  "
		}
		row := lead + paintTok(env, "text-weak", it.icon) + " " + it.text
		iconW := render.Width(it.icon)
		// The shortcut of the item on the right, before the close button of
		// the first row; the two cells on the right are the Pane_Handle.
		key := ""
		if it.key {
			key = navKey(env, it.action)
		}
		tail, tailW := "", 0
		if key != "" {
			tail, tailW = paintTok(env, "text-weaker", key), render.Width(key)
		}
		if i == 0 && w >= 16 {
			if tail != "" {
				tail += " "
				tailW++
			}
			tail += paintTok(env, "text-weak", "✕")
			tailW++
		}
		used := render.Width(lead) + iconW + 1 + render.Width(it.text)
		if room := w - used - 2 - tailW; tail != "" && room >= 1 {
			row += strings.Repeat(" ", room) + tail
		} else if i == 0 && w >= 16 {
			row += strings.Repeat(" ", max(w-used-3, 1)) + paintTok(env, "text-weak", "✕")
		}
		v.navHits = append(v.navHits, navHit{line: len(lines), action: it.action})
		lines = append(lines, row)
	}
	noteSidebar(w, len(lines))
	lines = append(lines, extraSidebarLines(env, id, w)...)
	if td := v.todoLines(env, env.State.Sessions[id], w-2); len(td) > 0 {
		lines = append(lines, "", paintTok(env, "text-weak", "Todos"))
		for _, l := range td {
			lines = append(lines, "  "+l)
		}
	}
	for i, l := range lines {
		lines[i] = render.Truncate(l, w)
	}
	// A row the session keys moved to scrolls into view, with a line of room
	// around it where there is some.
	if line, ok := focusLine(env); ok {
		sidebarGeom.mu.Lock()
		head, found := sidebarGeom.start["projects"]
		base := sidebarGeom.base
		sidebarGeom.mu.Unlock()
		if found {
			at := base + head + line
			if at-1 < v.sbScroll {
				v.sbScroll = max(at-1, 0)
			}
			if at+1 >= v.sbScroll+h {
				v.sbScroll = at + 2 - h
			}
		}
	}
	// A sidebar taller than the area scrolls with the wheel (Requirement 21.149).
	over := max(len(lines)-h, 0)
	v.sbScroll = max(0, min(v.sbScroll, over))
	noteSidebarView(len(lines), h, v.sbScroll)
	if len(lines) > h {
		lines = lines[v.sbScroll : v.sbScroll+h]
	}
	if len(footer)+len(keyHints) > 0 {
		for len(lines) < h {
			lines = append(lines, "")
		}
		lines = append(lines, keyHints...)
		for _, l := range footer {
			lines = append(lines, render.Truncate(l, w))
		}
	}
	return lines
}


// navKey is the shortcut a navigation row shows: a one-chord binding (an alt
// chord, say) rather than a leader sequence, else the first chord.
func navKey(env app.Env, a keys.Action) string {
	list := env.Keys.Keys(a)
	for _, k := range list {
		if !strings.Contains(k, "<leader>") && !strings.Contains(k, " ") {
			return k
		}
	}
	if len(list) > 0 {
		return strings.ReplaceAll(list[0], "<leader>", "ctrl+x ")
	}
	return ""
}

// sidebarKeyHints are the keys of the sidebar, pinned above its footer: the
// sessions of the list and the sidebar toggle. A short sidebar has none.
func sidebarKeyHints(env app.Env, w, h int) []string {
	if h < 16 || w < 18 {
		return nil
	}
	key := func(a keys.Action, def string) string {
		if k := env.Keys.Display(a); k != "" {
			return k
		}
		return def
	}
	next, prev := key(ActSidebarSessionNext, "ctrl+down"), key(ActSidebarSessionPrev, "ctrl+up")
	sessions := prev + "/" + next
	if prev == "ctrl+up" && next == "ctrl+down" {
		sessions = "ctrl+↑↓"
	}
	prof := theme.Profile{Theme: theme.Or(env.State.Theme.Colors), Mode: theme.Dark, Depth: theme.Truecolor, NoColor: theme.NoColor(os.Getenv)}
	if env.State.Theme.Mode == "light" {
		prof.Mode = theme.Light
	}
	// Each key is a keycap, as under the Composer.
	row := func(k, word string) string {
		return render.Truncate(composerui.KeyCap(prof, k)+" "+paintTok(env, "text-weak", word), w)
	}
	return []string{row(sessions, "switch session"), row(key(keys.ActSidebar, "ctrl+s"), "hide sidebar")}
}

// navClick runs the action of the navigation row at x, y (cells of the route
// body). It reports false for a click on any other row.
func (v *View) navClick(x, y int) (app.Outcome, bool) {
	sidebarGeom.mu.Lock()
	ok, w := sidebarGeom.ok, sidebarGeom.width
	sidebarGeom.mu.Unlock()
	if !ok || x < 0 || x >= w {
		return app.Outcome{}, false
	}
	line := y + v.sbScroll
	for _, n := range v.navHits {
		if n.line == line {
			return app.Outcome{Msgs: []any{app.RunAction{Action: n.action}}}, true
		}
	}
	return app.Outcome{}, false
}

func (v *View) contextLines(st store.State, id string, ss *store.SessionState) []string {
	strip := store.StatusStripOf(st, id)
	out := []string{"  Usage " + strip.ContextText()}
	if ss != nil {
		out = append(out, fmt.Sprintf("  Tokens %d in, %d out", ss.Meta.TokensInput, ss.Meta.TokensOutput))
		out = append(out, fmt.Sprintf("  Cost $%.2f", ss.Meta.Cost))
	}
	return out
}

// todoLines renders the newest todo tool call of the session.
func (v *View) todoLines(env app.Env, ss *store.SessionState, w int) []string {
	if ss == nil {
		return nil
	}
	msgs := ss.OrderedMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		for j := len(msgs[i].Parts) - 1; j >= 0; j-- {
			tv, ok := tools.ViewOf(msgs[i].Parts[j].Part)
			if ok && tools.Canonical(tv.Tool) == "todo" {
				ctx := tools.RenderCtx{Width: max(w, 1), Profile: v.profile(env)}
				// The registered todo filters decide which items show (Requirement 22.13).
				return tools.TodoLines(tv, ctx, func(items []store.TodoItem) []store.TodoItem {
					return store.VisibleTodos(env.State, ss.Meta.ID, items)
				})
			}
		}
	}
	return nil
}

// sidebarKey handles navigation keys while the overlay is open. It reports
// whether the action was consumed.
func (v *View) overlayAction(env app.Env, act string) (app.Outcome, bool) {
	list := env.State.SessionList
	switch act {
	case "up":
		if v.sbIdx > 0 {
			v.sbIdx--
		}
	case "down":
		if v.sbIdx < len(list)-1 {
			v.sbIdx++
		}
	case "enter":
		v.overlay = false
		if v.sbIdx >= 0 && v.sbIdx < len(list) {
			return app.Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: list[v.sbIdx].ID}}}}, true
		}
	case "esc":
		v.overlay = false
	default:
		return app.Outcome{}, false
	}
	return app.Outcome{}, true
}
