package store

import "testing"

func TestVisibleTodosIsIdentityWithoutFilters(t *testing.T) {
	todoFilters.mu.Lock()
	saved := todoFilters.list
	todoFilters.list = nil
	todoFilters.mu.Unlock()
	t.Cleanup(func() {
		todoFilters.mu.Lock()
		todoFilters.list = saved
		todoFilters.mu.Unlock()
	})
	items := []TodoItem{{"a", "completed"}, {"b", "pending"}}
	got := VisibleTodos(NewState(), "s", items)
	if len(got) != 2 || &got[0] != &items[0] {
		t.Fatalf("not the identity: %v", got)
	}
	RegisterTodoFilter("hide-done", func(_ State, _ string, in []TodoItem) []TodoItem {
		var out []TodoItem
		for _, it := range in {
			if it.Status != "completed" {
				out = append(out, it)
			}
		}
		return out
	})
	if got := VisibleTodos(NewState(), "s", items); len(got) != 1 || got[0].Content != "b" {
		t.Fatalf("filtered: %v", got)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate name must panic")
		}
	}()
	RegisterTodoFilter("hide-done", func(_ State, _ string, in []TodoItem) []TodoItem { return in })
}
