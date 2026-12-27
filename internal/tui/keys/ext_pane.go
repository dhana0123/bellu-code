package keys

// Actions that move keyboard focus between the panes of the Session_View
// (Requirement 21.93).
const (
	ActPaneFocusLeft  Action = "pane.focus_left"
	ActPaneFocusRight Action = "pane.focus_right"
)

// <leader> left and <leader> right are taken by the tab keys (Requirement 21.1),
// so the pane keys use the quote and the double quote, which no earlier default uses.
func init() {
	RegisterGroup("panes", []ExtAction{
		{ID: ActPaneFocusLeft, Title: "Pane: session", Ctx: CtxGlobal, Key: "<leader>left"},
		{ID: ActPaneFocusRight, Title: "Pane: right", Ctx: CtxGlobal, Key: "<leader>right"},
	})
}
