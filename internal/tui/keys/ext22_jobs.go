package keys

// ActJobsShow opens the Composer_Job_Tabs row above the Composer (Requirement
// 22.51). The reference default `<leader> j` already belongs to the Tasks panel
// (ActPanelTasks), and the shadow test allows one binding per sequence, so the
// default is `<leader> ctrl+b` (every plain `<leader>` character is taken).
const ActJobsShow Action = "session.jobs.show"

func init() {
	RegisterGroup("jobs22", []ExtAction{
		{ID: ActJobsShow, Title: "Show jobs", Ctx: CtxSession, Key: "<leader>ctrl+b"},
	})
}
