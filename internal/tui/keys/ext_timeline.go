package keys

// Timeline actions added by task 22.7 (Requirements 21.82, 21.83, 21.85, 21.89
// and the shell output action of task 22.6).
const (
	// ActJumpLastUser scrolls so the last user message is the first visible row.
	ActJumpLastUser Action = "timeline.jump_last_user"
	// ActGoToError goes to the last failing row (the `Go to error` action).
	ActGoToError Action = "timeline.goto_error"
	// ActGoToRequest goes to the row of the open permission or question
	// request (the `Go to request` action).
	ActGoToRequest Action = "timeline.goto_request"
	// ActToggleMarkdownSource switches `tui.markdown_source` and saves it.
	ActToggleMarkdownSource Action = "timeline.markdown_source.toggle"
	// ActToastAction runs the first button of the newest toast that has one
	// (Requirement 21.82), as a click on the button does.
	ActToastAction Action = "toast.action"
	// ActBackToParent opens the parent of a child session at the subagent row.
	ActBackToParent Action = "session.back_to_parent"
	// ActShellOutput opens the Shell_Output_Dialog of the shell command in the
	// selected message, or of the last shell command with a shell record.
	ActShellOutput Action = "timeline.shell_output"
)

func init() {
	RegisterGroup("timeline", []ExtAction{
		{ID: ActJumpLastUser, Title: "Jump to last user message", Ctx: CtxSession, Key: "<leader>^"},
		{ID: ActGoToError, Title: "Go to error", Ctx: CtxSession, Key: "<leader>-"},
		{ID: ActGoToRequest, Title: "Go to request", Ctx: CtxSession, Key: "<leader>_"},
		{ID: ActToastAction, Title: "Run the toast action", Ctx: CtxGlobal, Key: "<leader>tab"},
		{ID: ActToggleMarkdownSource, Title: "Toggle markdown source", Ctx: CtxSession, Key: "<leader>;"},
		{ID: ActBackToParent, Title: "Back to parent session", Ctx: CtxSession, Key: "<leader><"},
		{ID: ActShellOutput, Title: "View shell output", Ctx: CtxSession, Key: "<leader>+"},
	})
}
