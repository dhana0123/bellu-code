package keys

// ActShowScriptDetails opens the code-mode Dialog of the last `codemode` tool
// call of the session (the action `Show script details`, Requirement 22.39).
const ActShowScriptDetails Action = "timeline.script_details"

func init() {
	RegisterGroup("tools22", []ExtAction{
		{ID: ActShowScriptDetails, Title: "Show script details", Ctx: CtxSession, Key: "<leader>ctrl+k"},
	})
}
