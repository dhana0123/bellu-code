package keys

// Actions of task 23.8 (Requirements 22.11 to 22.16): clear the session, hide
// and show completed todos, and the debug info Dialog. The default keys are
// leader+ctrl chords that no other action binds. All are in the
// Command_Palette.
const (
	// ActSessionClear closes the active Session_Tab and opens the Home_View.
	ActSessionClear Action = "session.clear"
	// ActTodosClearCompleted hides the completed todo items locally.
	ActTodosClearCompleted Action = "todos.clear_completed"
	// ActTodosShowCompleted shows the hidden completed todo items again.
	ActTodosShowCompleted Action = "todos.show_completed"
	// ActDebugInfo opens the `Debug` Dialog.
	ActDebugInfo Action = "app.debug_info"
)

func init() {
	RegisterGroup("cmds22", []ExtAction{
		{ID: ActSessionClear, Title: "Clear session", Ctx: CtxSession, Key: "<leader>ctrl+n"},
		{ID: ActTodosClearCompleted, Title: "Clear completed todos", Ctx: CtxSession, Key: "<leader>ctrl+t"},
		{ID: ActTodosShowCompleted, Title: "Show completed todos", Ctx: CtxSession, Key: "<leader>ctrl+g"},
		{ID: ActDebugInfo, Title: "View debug info", Ctx: CtxGlobal, Key: "<leader>ctrl+d"},
	})
}
