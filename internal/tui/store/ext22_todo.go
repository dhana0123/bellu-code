package store

import (
	"strings"
	"sync"
)

// The local filter of completed todo items (Requirements 22.13 and 22.14). The
// Core has no operation that writes todos, so `Clear completed todos` only
// hides the completed items in the TUI. The hide is tied to the todo list the
// user saw (its signature): a later todo tool call replaces that list, the
// signature no longer matches and the hide ends.

// TodoSource returns the todo items of the newest todo tool call of a session,
// nil when it has none. The session view sets it, because the todo items are
// parsed from tool parts by timeline/tools.
var TodoSource func(s State, sessionID string) []TodoItem

var todoHidden = struct {
	mu  sync.Mutex
	sig map[string]string // session id -> signature of the list that was cleared
}{sig: map[string]string{}}

// TodoSignature identifies a todo list by its items and statuses.
func TodoSignature(items []TodoItem) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString(it.Status)
		b.WriteByte(0)
		b.WriteString(it.Content)
		b.WriteByte(1)
	}
	return b.String()
}

// HasCompletedTodo reports whether an item has the status completed.
func HasCompletedTodo(items []TodoItem) bool {
	for _, it := range items {
		if it.Status == "completed" {
			return true
		}
	}
	return false
}

// HideCompletedTodos hides the completed items of the list items of a session.
func HideCompletedTodos(sessionID string, items []TodoItem) {
	todoHidden.mu.Lock()
	defer todoHidden.mu.Unlock()
	todoHidden.sig[sessionID] = TodoSignature(items)
}

// ShowCompletedTodos ends the hide of a session. It reports whether one was
// active.
func ShowCompletedTodos(sessionID string) bool {
	todoHidden.mu.Lock()
	defer todoHidden.mu.Unlock()
	_, ok := todoHidden.sig[sessionID]
	delete(todoHidden.sig, sessionID)
	return ok
}

// TodosHidden reports whether the completed items of a session are hidden for
// the list items.
func TodosHidden(sessionID string, items []TodoItem) bool {
	todoHidden.mu.Lock()
	defer todoHidden.mu.Unlock()
	sig, ok := todoHidden.sig[sessionID]
	return ok && sig == TodoSignature(items)
}

// ForgetHiddenTodos drops the hide of every session for which keep is false,
// for the sessions that are closed.
func ForgetHiddenTodos(keep func(sessionID string) bool) {
	todoHidden.mu.Lock()
	defer todoHidden.mu.Unlock()
	for id := range todoHidden.sig {
		if !keep(id) {
			delete(todoHidden.sig, id)
		}
	}
}

// HiddenTodoSessions returns how many sessions have a hide (for tests).
func HiddenTodoSessions() int {
	todoHidden.mu.Lock()
	defer todoHidden.mu.Unlock()
	return len(todoHidden.sig)
}

func init() {
	RegisterTodoFilter("completed-hidden", func(_ State, sessionID string, items []TodoItem) []TodoItem {
		if !TodosHidden(sessionID, items) {
			return items
		}
		out := make([]TodoItem, 0, len(items))
		for _, it := range items {
			if it.Status != "completed" {
				out = append(out, it)
			}
		}
		return out
	})
}
