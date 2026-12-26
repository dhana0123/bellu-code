package session

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/timeline/tools"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func drawTodos(t *rapid.T, label string) []store.TodoItem {
	n := rapid.IntRange(0, 9).Draw(t, label+" count")
	items := make([]store.TodoItem, n)
	for i := range items {
		items[i] = store.TodoItem{
			Content: "item" + strconv.Itoa(i) + rapid.SampledFrom([]string{"a", "b", "c"}).Draw(t, label+" suffix"),
			Status:  rapid.SampledFrom([]string{"pending", "in_progress", "completed", "completed", "cancelled"}).Draw(t, label+" status"),
		}
	}
	return items
}

// Feature: bellu-code-tui, Property 97: Hiding completed todos keeps the rest
// **Validates: Requirements 22.13, 22.14**
func TestPropHidingCompletedTodosKeepsTheRest(t *testing.T) {
	const sid = "prop97"
	t.Cleanup(func() { store.ShowCompletedTodos(sid) })
	termtest.Check(t, func(t *rapid.T) {
		store.ShowCompletedTodos(sid)
		items := drawTodos(t, "list")
		st := store.NewState()

		if got := store.VisibleTodos(st, sid, items); !slices.Equal(got, items) {
			t.Fatalf("before the hide the view is %v, want the whole list %v", got, items)
		}
		store.HideCompletedTodos(sid, items)

		var rest, done []store.TodoItem
		for _, it := range items {
			if it.Status == "completed" {
				done = append(done, it)
			} else {
				rest = append(rest, it)
			}
		}
		got := store.VisibleTodos(st, sid, items)
		if !slices.Equal(got, rest) && !(len(got) == 0 && len(rest) == 0) {
			t.Fatalf("hidden view %v, want the items that are not completed in order %v", got, rest)
		}
		// The hidden and the shown items together are the list.
		if len(got)+len(done) != len(items) {
			t.Fatalf("%d shown + %d hidden != %d items", len(got), len(done), len(items))
		}
		merged := append(slices.Clone(got), done...)
		slices.SortStableFunc(merged, func(a, b store.TodoItem) int { return strings.Compare(a.Content, b.Content) })
		all := slices.Clone(items)
		slices.SortStableFunc(all, func(a, b store.TodoItem) int { return strings.Compare(a.Content, b.Content) })
		if !slices.Equal(merged, all) {
			t.Fatalf("shown %v and hidden %v do not make %v", got, done, items)
		}

		// A different list restores the full view.
		other := drawTodos(t, "other")
		if !slices.Equal(other, items) {
			if got := store.VisibleTodos(st, sid, other); !slices.Equal(got, other) {
				t.Fatalf("a different list %v shows %v", other, got)
			}
		}
		// And so does showing them again.
		store.ShowCompletedTodos(sid)
		if got := store.VisibleTodos(st, sid, items); !slices.Equal(got, items) {
			t.Fatalf("after showing, the view is %v, want %v", got, items)
		}
	})
}

// Feature: bellu-code-tui, Property 97: the Timeline todo rows follow the same filter
// **Validates: Requirements 22.13, 22.14**
func TestPropTimelineTodoRowHidesOnlyCompletedItems(t *testing.T) {
	const sid = "prop97rows"
	t.Cleanup(func() { store.ShowCompletedTodos(sid) })
	prof := theme.Profile{NoColor: true}
	termtest.Check(t, func(t *rapid.T) {
		store.ShowCompletedTodos(sid)
		items := drawTodos(t, "list")
		if len(items) == 0 {
			return
		}
		type todo struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		}
		var in []todo
		for _, it := range items {
			in = append(in, todo{it.Content, it.Status})
		}
		data, _ := json.Marshal(map[string]any{"tool": "todo", "status": "completed", "input": map[string]any{"todos": in}})
		msg := &store.MessageState{
			Meta:  wire.Message{ID: "m1", SessionID: sid, Role: "assistant"},
			Parts: []store.PartState{{Part: wire.Part{ID: "t1", MessageID: "m1", SessionID: sid, Type: "tool", Data: data}}},
		}
		build := func() []timeline.Row {
			return timeline.BuildRows([]*store.MessageState{msg}, timeline.RowOpts{SessionID: sid})
		}
		if rows := build(); len(rows) != 1 || rows[0].Kind == RowTodoFiltered {
			t.Fatalf("before the hide: %d rows, kind %v", len(rows), rows[0].Kind)
		}
		store.HideCompletedTodos(sid, items)
		var rest []string
		for _, it := range items {
			if it.Status != "completed" {
				rest = append(rest, it.Content)
			}
		}
		rows := build()
		if len(rest) == 0 {
			if len(rows) != 0 {
				t.Fatalf("every item is completed but %d rows stay", len(rows))
			}
			return
		}
		if len(rows) != 1 || rows[0].Kind != RowTodoFiltered {
			t.Fatalf("hidden list gives rows %+v", rows)
		}
		tv, _ := tools.ViewOf(rows[0].Parts[0])
		lines := tools.TodoLines(tv, tools.RenderCtx{Width: 80, Profile: prof}, dropCompleted)
		text := render.Plain(strings.Join(lines, "\n"))
		for _, it := range items {
			if has := strings.Contains(text, it.Content); has != (it.Status != "completed") {
				t.Fatalf("item %v shown = %v in %q", it, has, text)
			}
		}
	})
}
