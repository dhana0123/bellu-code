package tools

import "github.com/dhana0123/bellu-code/internal/tui/store"

// TodoItems returns the items of a todo tool view.
func TodoItems(v ToolView) []store.TodoItem {
	raw := todoItems(v)
	out := make([]store.TodoItem, len(raw))
	for i, it := range raw {
		out[i] = store.TodoItem{Content: it.content, Status: it.status}
	}
	return out
}

// TodoLines draws a todo view like Todo, with the items passed through filter
// first. A nil filter gives the same lines as Todo. When the filter leaves no
// item of a non-empty list, TodoLines returns nil so the caller can leave the
// section out.
func TodoLines(v ToolView, ctx RenderCtx, filter func([]store.TodoItem) []store.TodoItem) []string {
	if filter == nil {
		return Todo(v, ctx)
	}
	all := TodoItems(v)
	if v.Status != "completed" || len(all) == 0 {
		return []string{Header(v, ctx)}
	}
	vis := filter(all)
	if len(vis) == 0 {
		return nil
	}
	lines := []string{"# Todos"}
	for _, it := range vis {
		lines = append(lines, paintTodo(ctx.Profile, todoItem{content: it.Content, status: it.Status}))
	}
	return lines
}
