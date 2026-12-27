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

// KeyLeaderTimeout is how many milliseconds the TUI waits for the second key
// of a Leader_Sequence before it opens the Which_Key_Panel.
const KeyLeaderTimeout = "leader.timeout"

// DefaultLeaderTimeoutMS is the leader timeout when the setting is absent.
const DefaultLeaderTimeoutMS = 2000

func init() {
	RegisterExt(Key{
		Name: KeyLeaderTimeout, Env: "BELLU_TUI_LEADER_TIMEOUT", Kind: KindInt, Default: DefaultLeaderTimeoutMS,
		Min: 100, Max: 10000,
		Doc: "Milliseconds to wait for the second key of a leader sequence before the which-key panel opens.",
	})
}

// LeaderTimeoutMS returns the leader timeout in milliseconds.
func (p Prefs) LeaderTimeoutMS() int {
	if n := p.Int(KeyLeaderTimeout); n > 0 {
		return n
	}
	return DefaultLeaderTimeoutMS
}
