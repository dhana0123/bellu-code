package keys

// Actions of the dialogs added for Requirement 21 (task 22.6). The shortcuts
// use leader letters, digits and punctuation that no built-in action binds.
const (
	ActOpenRecent     Action = "dialog.open_recent"
	ActVariantCycle   Action = "variant.cycle"
	ActVariantList    Action = "variant.list"
	ActSkillPicker    Action = "skill.picker"
	ActForkDialog     Action = "session.fork_dialog"
	ActWorkspaces     Action = "workspace.list"
	ActWorktreeCreate Action = "workspace.create"
)

func init() {
	RegisterGroup("dialogs21", []ExtAction{
		{ID: ActOpenRecent, Title: "Open recent session or project", Ctx: CtxGlobal, Key: "<leader>O"},
		{ID: ActVariantCycle, Title: "Cycle reasoning variant", Ctx: CtxGlobal, Key: "ctrl+t"},
		{ID: ActVariantList, Title: "Select reasoning variant", Ctx: CtxGlobal, Key: "<leader>%"},
		{ID: ActSkillPicker, Title: "Skills", Ctx: CtxGlobal, Key: "<leader>K"},
		{ID: ActForkDialog, Title: "Fork session", Ctx: CtxSession, Key: "<leader>U"},
		{ID: ActWorkspaces, Title: "Workspaces (worktrees)", Ctx: CtxGlobal, Key: "<leader>X"},
		{ID: ActWorktreeCreate, Title: "Create worktree", Ctx: CtxGlobal, Key: "<leader>="},
	})
}
