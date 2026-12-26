package keys

// Actions of task 23.10 (Requirements 22.63 to 22.67). Both are leader plus a
// ctrl or alt chord in the session context, which no other action binds. Both are in
// the Command_Palette.
const (
	// ActWorkingDirectory opens the working-directory menu of the session:
	// Copy path, Reveal folder and Move session (Requirement 22.63).
	ActWorkingDirectory Action = "workspace.workdir"
	// ActMoveDraft asks for a branch name, creates a worktree with the active
	// session and keeps the draft in the Composer (Requirement 22.66).
	ActMoveDraft Action = "workspace.move_draft"
)

func init() {
	RegisterGroup("workspace22", []ExtAction{
		{ID: ActWorkingDirectory, Title: "Working directory", Ctx: CtxSession, Key: "<leader>ctrl+w"},
		{ID: ActMoveDraft, Title: "Move draft to new worktree", Ctx: CtxSession, Key: "<leader>alt+n"},
	})
}
