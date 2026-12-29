package prefs

// Preferences of task 23.8 (Requirements 22.70 to 22.72): when the Session_Tab
// strip shows, which tabs it lists and what marks each tab.
const (
	// KeyTabsMode is `auto` (strip while more than one session is open), `on`
	// (while at least one is open) or `off` (never). The Settings page lists it
	// as `Session tabs`.
	KeyTabsMode = "tui.tabs_mode"
	// KeyTabsScope is `all` or `directory` (only the tabs whose session has the
	// directory of the active session).
	KeyTabsScope = "tui.tabs_scope"
	// KeyTabsIndicators is `numbers` or `status` (a state glyph per tab).
	KeyTabsIndicators = "tui.tabs_indicators"
)

// Values of the tab preferences.
const (
	TabsModeAuto = "auto"
	TabsModeOn   = "on"
	TabsModeOff  = "off"

	TabsScopeAll       = "all"
	TabsScopeDirectory = "directory"

	TabsIndicatorNumbers = "numbers"
	TabsIndicatorStatus  = "status"
)

func init() {
	RegisterExt(Key{
		Name: KeyTabsMode, Env: "BELLU_TUI_TABS_MODE", Kind: KindString, Default: TabsModeAuto,
		Enum: []string{TabsModeAuto, TabsModeOn, TabsModeOff},
		Doc:  "Session tabs: auto shows the strip while more than one session is open, on while one is open, off never.",
	})
	RegisterExt(Key{
		Name: KeyTabsScope, Env: "BELLU_TUI_TABS_SCOPE", Kind: KindString, Default: TabsScopeDirectory,
		Enum: []string{TabsScopeAll, TabsScopeDirectory},
		Doc:  "Which Session_Tabs the strip lists: all, or only those of the active session's directory.",
	})
	RegisterExt(Key{
		Name: KeyTabsIndicators, Env: "BELLU_TUI_TABS_INDICATORS", Kind: KindString, Default: TabsIndicatorStatus,
		Enum: []string{TabsIndicatorNumbers, TabsIndicatorStatus},
		Doc:  "Tab marks: numbers, or a state glyph per tab (busy, error, activity, idle).",
	})
}
