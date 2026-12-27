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
