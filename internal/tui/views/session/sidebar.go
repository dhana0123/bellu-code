package session

import (
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
)

// renderSidebar draws the sessions with pending badges, then context usage,
// changed files and todos, each section as far as the height allows.
func (v *View) renderSidebar(env app.Env, id string, w, h int) []string {
	st := env.State
	// Registered footer rows stay at the bottom while the sections scroll above
	// them (Requirement 22.59).
	footer := v.sidebarFooter(env, id, w, h)
	h -= len(footer)
	var lines []string
	// The heading row has a close button at the right edge (✕).
	head := "Sessions"
	if w >= 12 {
		// Two cells stay free on the right: they are the Pane_Handle.
		head += strings.Repeat(" ", w-render.Width(head)-3) + paintTok(env, "text-weak", "✕") + "  "
	}
	lines = append(lines, head)
	list := st.SessionList
	room := max(h/2, 3)
	start := 0
	if v.overlay && v.sbIdx >= room-1 {
		start = v.sbIdx - room + 2
	}
	for i := start; i < len(list) && len(lines) < room; i++ {
		x := list[i]
		mark := "  "
		if x.ID == id {
			mark = "▸ "
		}
		if v.overlay && i == v.sbIdx {
			mark = "> "
		}
		indent := ""
		if x.ParentID != "" {
			indent = "  "
		}
		title := x.Title
		if title == "" {
			title = x.ID
		}
		badge := ""
		if x.Busy { // no pending badge (Requirement 8.11)
			badge = " …"
		}
		lines = append(lines, render.Truncate(mark+indent+title, w-render.Width(badge))+badge)
	}
	if len(list) == 0 {
		lines = append(lines, "  No sessions")
	}
	ss := st.Sessions[id]
	lines = append(lines, "", "Context")
	lines = append(lines, v.contextLines(st, id, ss)...)
	lines = append(lines, "", "Changed files")
	if ss == nil || len(ss.Diff) == 0 {
		lines = append(lines, "  none")
	} else {
		for _, f := range ss.Diff {
			stat := fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)
			if f.Binary {
				stat = "binary"
			}
			lines = append(lines, "  "+render.Truncate(f.Path, w-3-render.Width(stat))+" "+stat)
		}
	}
	if td := v.todoLines(env, ss, w-2); len(td) > 0 {
		lines = append(lines, "", "Todos")
		for _, l := range td {
			lines = append(lines, "  "+l)
		}
	}
	noteSidebar(w, len(lines))
	lines = append(lines, extraSidebarLines(env, id, w)...)
	for i, l := range lines {
		lines[i] = render.Truncate(l, w)
	}
	// A sidebar taller than the area scrolls with the wheel (Requirement 21.149).
	over := max(len(lines)-h, 0)
	v.sbScroll = max(0, min(v.sbScroll, over))
	noteSidebarView(len(lines), h, v.sbScroll)
	if len(lines) > h {
		lines = lines[v.sbScroll : v.sbScroll+h]
	}
	if len(footer) > 0 {
		for len(lines) < h {
			lines = append(lines, "")
		}
		for _, l := range footer {
			lines = append(lines, render.Truncate(l, w))
		}
	}
	return lines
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
