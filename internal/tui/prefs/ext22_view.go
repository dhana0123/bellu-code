package prefs

// Preferences of task 23.6 (Requirements 22.1 to 22.10).
const (
	// KeySubmitScroll is `bottom` (jump to the newest row when a prompt is
	// sent) or `keep` (leave the scroll position).
	KeySubmitScroll = "tui.submit_scroll"
	// KeyScrollbar draws the session Scrollbar beside the Timeline.
	KeyScrollbar = "tui.scrollbar"
	// KeyVerbosity is the Verbosity_Level: `low`, `medium` or `high`.
	KeyVerbosity = "tui.verbosity"
)

// Verbosity levels and submit-scroll values.
const (
	VerbosityLow    = "low"
	VerbosityMedium = "medium"
	VerbosityHigh   = "high"

	SubmitScrollBottom = "bottom"
	SubmitScrollKeep   = "keep"
)

func init() {
	RegisterExt(Key{
		Name: KeySubmitScroll, Env: "BELLU_TUI_SUBMIT_SCROLL", Kind: KindString, Default: SubmitScrollBottom,
		Enum: []string{SubmitScrollBottom, SubmitScrollKeep},
		Doc:  "Scroll on send: bottom jumps to the latest row, keep leaves the scroll position.",
	})
	RegisterExt(Key{
		Name: KeyScrollbar, Env: "BELLU_TUI_SCROLLBAR", Kind: KindBool, Default: false,
		Doc: "Show the session scrollbar beside the Timeline.",
	})
	RegisterExt(Key{
		Name: KeyVerbosity, Env: "BELLU_TUI_VERBOSITY", Kind: KindString, Default: VerbosityMedium,
		Enum: []string{VerbosityLow, VerbosityMedium, VerbosityHigh},
		Doc:  "Verbosity of the Timeline: low folds tool runs into summaries, high expands every group.",
	})
}
