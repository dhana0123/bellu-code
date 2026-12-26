package keys

// Turn_Footer actions of task 23.2 (Requirements 22.23 and 22.25). Both are in the
// Command_Palette. The keys are leader chords with a control key, which no
// other action uses.
const (
	// ActCycleTurnSummary cycles `tui.turn_summary` and saves it.
	ActCycleTurnSummary Action = "timeline.turn_summary.cycle"
	// ActToggleTPS switches `tui.tps` and saves it.
	ActToggleTPS Action = "timeline.tps.toggle"
)

func init() {
	RegisterGroup("turn", []ExtAction{
		{ID: ActCycleTurnSummary, Title: "Cycle turn summary", Ctx: CtxSession, Key: "<leader>ctrl+y"},
		{ID: ActToggleTPS, Title: "Show tokens per second", Ctx: CtxSession, Key: "<leader>ctrl+o"},
	})
}
