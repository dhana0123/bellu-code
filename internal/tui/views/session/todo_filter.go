package session

import (
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
)

// The completed-todo filter in the Timeline (Requirement 22.13). The sidebar
// reads the filter through store.VisibleTodos; the todo rows of the Timeline
// are replaced by rows of this kind while the hide of the session matches the
// list of the row.

// RowTodoFiltered is the kind of a todo tool row that hides completed items.
const RowTodoFiltered timeline.RowKind = "todo_filtered"

const todoFilterTag = 1

// newestTodos returns the items of the newest todo tool call of a session.
func newestTodos(s store.State, sessionID string) []store.TodoItem {
	ss := s.Sessions[sessionID]
	if ss == nil {
		return nil
	}
	msgs := ss.OrderedMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		for j := len(msgs[i].Parts) - 1; j >= 0; j-- {
			if tv, ok := tools.ViewOf(msgs[i].Parts[j].Part); ok && tools.Canonical(tv.Tool) == "todo" {
				return tools.TodoItems(tv)
			}
		}
	}
	return nil
}

func dropCompleted(items []store.TodoItem) []store.TodoItem {
	out := make([]store.TodoItem, 0, len(items))
	for _, it := range items {
		if it.Status != "completed" {
			out = append(out, it)
		}
	}
	return out
}

// todoRowsPass swaps the todo rows whose list is hidden, and drops a row that
// has no item left.
func todoRowsPass(rows []timeline.Row, ctx timeline.RowCtx) []timeline.Row {
	if ctx.SessionID == "" {
		return rows
	}
	var out []timeline.Row
	for i, r := range rows {
		repl, drop := todoRow(r, ctx.SessionID)
		if !drop && repl == nil {
			if out != nil {
				out = append(out, r)
			}
			continue
		}
		if out == nil {
			// Non-nil even when the row is the first one, so the pass returns
			// the shortened list and not the original rows.
			out = append(make([]timeline.Row, 0, len(rows)), rows[:i]...)
		}
		if !drop {
			out = append(out, *repl)
		}
	}
	if out == nil {
		return rows
	}
	return out
}

func todoRow(r timeline.Row, sessionID string) (repl *timeline.Row, drop bool) {
	if r.Kind != timeline.RowTool || tools.Canonical(r.Tool) != "todo" || len(r.Parts) == 0 {
		return nil, false
	}
	tv, ok := tools.ViewOf(r.Parts[0])
	if !ok || tv.Status != "completed" {
		return nil, false
	}
	items := tools.TodoItems(tv)
	if len(items) == 0 || !store.TodosHidden(sessionID, items) {
		return nil, false
	}
	if len(dropCompleted(items)) == 0 {
		return nil, true
	}
	n := r
	n.Kind = RowTodoFiltered
	n.Version = r.Version*2 + todoFilterTag
	return &n, false
}

func init() {
	store.TodoSource = newestTodos
	timeline.RegisterPostRows(todoRowsPass)
	timeline.RegisterRowRenderer(RowTodoFiltered, func(row timeline.Row, ctx timeline.RowRenderCtx) []string {
		if len(row.Parts) == 0 {
			return nil
		}
		tv, ok := tools.ViewOf(row.Parts[0])
		if !ok {
			return nil
		}
		lines := tools.TodoLines(tv, tools.RenderCtx{Width: ctx.Width, Profile: ctx.Profile, Expanded: ctx.Expanded},
			func(items []store.TodoItem) []store.TodoItem { return dropCompleted(items) })
		for i, l := range lines {
			lines[i] = render.Truncate(l, ctx.Width)
		}
		return lines
	})
}
