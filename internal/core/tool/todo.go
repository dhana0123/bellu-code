package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
)

// TodoName is the tool name the model calls.
const TodoName = "todo"

// TodoItem is one entry of a session's todo list.
type TodoItem struct {
	Content string `json:"content"`
	// Status is pending, in_progress, completed or cancelled.
	Status string `json:"status"`
}

// TodoStore keeps the todo list of each session in memory.
type TodoStore struct {
	mu    sync.Mutex
	lists map[string][]TodoItem
}

// NewTodoStore returns an empty store.
func NewTodoStore() *TodoStore { return &TodoStore{lists: map[string][]TodoItem{}} }

// Get returns a copy of the session's list.
func (s *TodoStore) Get(sessionID string) []TodoItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]TodoItem(nil), s.lists[sessionID]...)
}

// Set replaces the session's list.
func (s *TodoStore) Set(sessionID string, items []TodoItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(items) == 0 {
		delete(s.lists, sessionID)
		return
	}
	s.lists[sessionID] = append([]TodoItem(nil), items...)
}

// Todo replaces the todo list of the calling session.
type Todo struct {
	store *TodoStore
}

// NewTodo builds the todo tool on a store.
func NewTodo(store *TodoStore) *Todo { return &Todo{store: store} }

func (*Todo) Name() string { return TodoName }

func (*Todo) Description() string {
	return "Create and update a todo list for the current session. The user sees it as your working plan.\n" +
		"Use it proactively when a task has 3 or more distinct steps, or when the user gives several tasks or asks for a todo list. " +
		"Skip it for a single simple task or a purely conversational request. When in doubt, use it.\n" +
		"- Send the full list on every call; it replaces the previous one.\n" +
		"- Mark items `in_progress` when you start them and `completed` as soon as they're actually done.\n" +
		"- Only call it when the list changes."
}

func (*Todo) InputSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"todos": {
				Type:        "array",
				Description: "The updated todo list",
				Items: &jsonschema.Schema{
					Type: "object",
					Properties: map[string]*jsonschema.Schema{
						"content": {Type: "string", Description: "Brief description of the task"},
						"status": {
							Type:        "string",
							Enum:        []any{"pending", "in_progress", "completed", "cancelled"},
							Description: "Current status of the task: pending, in_progress, completed, cancelled",
						},
					},
					Required: []string{"content", "status"},
				},
			},
		},
		Required: []string{"todos"},
	}
}

func (*Todo) Target(json.RawMessage) (Target, error) { return Target{}, nil }

func (t *Todo) Run(_ context.Context, call Call) (Result, error) {
	var in struct {
		Todos []TodoItem `json:"todos"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	t.store.Set(call.SessionID, in.Todos)
	return Result{Text: SummarizeTodos(in.Todos), Metadata: map[string]any{"todos": in.Todos}}, nil
}

// SummarizeTodos describes a list in one line, the text the model gets back.
func SummarizeTodos(todos []TodoItem) string {
	if len(todos) == 0 {
		return "Todos cleared"
	}
	count := func(status string) int {
		n := 0
		for _, t := range todos {
			if t.Status == status {
				n++
			}
		}
		return n
	}
	parts := []string{fmt.Sprintf("%d/%d completed", count("completed"), len(todos))}
	for _, status := range []string{"in_progress", "pending", "cancelled"} {
		if n := count(status); n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, strings.ReplaceAll(status, "_", " ")))
		}
	}
	text := "Todos updated: " + strings.Join(parts, ", ")
	var active []string
	for _, t := range todos {
		if t.Status == "in_progress" {
			b, _ := json.Marshal(t.Content)
			active = append(active, string(b))
		}
	}
	if len(active) > 0 {
		text += ". In progress: " + strings.Join(active, ", ")
	}
	return text
}
