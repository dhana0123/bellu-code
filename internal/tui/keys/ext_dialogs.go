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
		{ID: ActOpenRecent, Title: "Open session or project", Ctx: CtxGlobal, Key: "ctrl+o"},
		{ID: ActVariantCycle, Title: "Variant cycle", Ctx: CtxGlobal, Key: "ctrl+t"},
		{ID: ActVariantList, Title: "Switch model variant", Ctx: CtxGlobal},
		{ID: ActSkillPicker, Title: "Skills", Ctx: CtxGlobal},
		{ID: ActForkDialog, Title: "Fork session", Ctx: CtxSession},
		{ID: ActWorkspaces, Title: "Manage workspaces", Ctx: CtxGlobal},
		{ID: ActWorktreeCreate, Title: "Create worktree", Ctx: CtxGlobal},
	})
}
