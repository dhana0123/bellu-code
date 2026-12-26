package prefs

// Preference names of the Turn_Footer (Requirements 22.23 to 22.25).
const (
	// KeyTurnSummary is `tui.turn_summary`: off, basic or detailed.
	KeyTurnSummary = "turn_summary"
	// KeyTPS is `tui.tps`: show the output speed in the Turn_Footer.
	KeyTPS = "tps"
)

// Values of `tui.turn_summary`.
const (
	TurnSummaryOff      = "off"
	TurnSummaryBasic    = "basic"
	TurnSummaryDetailed = "detailed"
)

func init() {
	RegisterExt(Key{
		Name: KeyTurnSummary, Env: "BELLU_TUI_TURN_SUMMARY", Kind: KindString,
		Default: TurnSummaryBasic, Enum: []string{TurnSummaryOff, TurnSummaryBasic, TurnSummaryDetailed},
		Doc: "Turn summary under each assistant turn: off, basic (agent, model, time) or detailed (adds tokens and tools).",
	})
	RegisterExt(Key{
		Name: KeyTPS, Env: "BELLU_TUI_TPS", Kind: KindBool, Default: true,
		Doc: "Show tokens per second in the turn summary.",
	})
}

// TurnSummary returns tui.turn_summary: off, basic or detailed.
func (p Prefs) TurnSummary() string {
	switch s := p.String(KeyTurnSummary); s {
	case TurnSummaryOff, TurnSummaryDetailed:
		return s
	}
	return TurnSummaryBasic
}

// ShowTPS reports tui.tps.
func (p Prefs) ShowTPS() bool { return p.Bool(KeyTPS) }

// NextTurnSummary is the value after cur when the action cycles the setting:
// off, basic, detailed, off.
func NextTurnSummary(cur string) string {
	switch cur {
	case TurnSummaryOff:
		return TurnSummaryBasic
	case TurnSummaryBasic:
		return TurnSummaryDetailed
	}
	return TurnSummaryOff
}
