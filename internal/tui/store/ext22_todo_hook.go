package store

import (
	"sort"
	"strings"
	"sync"
)

// TodoItem is one entry of a todo list as the sidebar and the Timeline show it.
type TodoItem struct {
	Content string
	Status  string
}

// TodoFilter returns the items of a session that are visible. It must not
// change items; it returns a new slice or items itself.
type TodoFilter func(s State, sessionID string, items []TodoItem) []TodoItem

type namedTodoFilter struct {
	name     string
	priority int
	fn       TodoFilter
}

var todoFilters = struct {
	mu   sync.RWMutex
	list []namedTodoFilter // sorted by priority, then name
}{}

// RegisterTodoFilter adds a filter that VisibleTodos applies, in order of
// priority (0) and then name. It panics on an empty or duplicate name or a nil
// function. Call it from an init function.
func RegisterTodoFilter(name string, fn TodoFilter) {
	if strings.TrimSpace(name) == "" || fn == nil {
		panic("store: RegisterTodoFilter: needs a name and a function")
	}
	todoFilters.mu.Lock()
	defer todoFilters.mu.Unlock()
	for _, f := range todoFilters.list {
		if f.name == name {
			panic("store: RegisterTodoFilter: duplicate filter " + name)
		}
	}
	todoFilters.list = append(todoFilters.list, namedTodoFilter{name: name, fn: fn})
	sort.SliceStable(todoFilters.list, func(i, j int) bool { return todoFilters.list[i].name < todoFilters.list[j].name })
}

// VisibleTodos returns the todo items of the session that the sidebar and the
// Timeline show. It is the identity (the same slice) while no filter is
// registered.
func VisibleTodos(s State, sessionID string, items []TodoItem) []TodoItem {
	todoFilters.mu.RLock()
	list := todoFilters.list
	todoFilters.mu.RUnlock()
	for _, f := range list {
		items = f.fn(s, sessionID, items)
	}
	return items
}
