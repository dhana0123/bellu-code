package prefs

// KeyShortcutHints is the "Shortcut hints" setting: when on, the prompt footer
// shows `shift+tab agents  ctrl+p commands` (Requirement 7.10).
const KeyShortcutHints = "tui.shortcut_hints"

func init() {
	RegisterExt(Key{
		Name: KeyShortcutHints, Env: "BELLU_TUI_SHORTCUT_HINTS", Kind: KindBool, Default: true,
		Doc: "Show the agents and commands shortcut hints in the prompt footer.",
	})
}

// KeySessionHeader is the "Session header" setting: when on, the session shows
// the `# <title>` row with the token count, context percent and cost.
const KeySessionHeader = "tui.session_header"

func init() {
	RegisterExt(Key{
		Name: KeySessionHeader, Env: "BELLU_TUI_SESSION_HEADER", Kind: KindBool, Default: true,
		Doc: "Show the session title row with tokens, context and cost.",
	})
}
