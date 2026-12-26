package keys

import "sync"

// Actions of task 22.9 (Requirements 21.102 to 21.124): theme, update,
// reload, diagnostics and the setting toggles.
const (
	// ActThemeLock opens the dialog that locks the theme mode.
	ActThemeLock Action = "theme.lock"
	// ActThemeTerminal selects the theme derived from the terminal colors.
	ActThemeTerminal Action = "theme.terminal"
	// ActUpdate opens the Update dialog.
	ActUpdate Action = "app.update"
	// ActReloadConfig re-reads the configuration.
	ActReloadConfig Action = "config.reload"
	// ActDiagnostics opens the Diagnostics_Screen.
	ActDiagnostics Action = "app.diagnostics"

	ActToggleAnimations   Action = "toggle.animations"
	ActToggleFileContext  Action = "toggle.file_context"
	ActToggleDiffWrap     Action = "toggle.diff_wrap"
	ActTogglePasteSummary Action = "toggle.paste_summary"
)

// Every action needs one default binding (Property 37). The theme, update,
// reload and diagnostics actions use leader punctuation that no other action
// binds. The toggles use alt with punctuation, which keeps the leader
// panel from growing further.
func init() {
	RegisterGroup("screens", []ExtAction{
		{ID: ActThemeLock, Title: "Lock theme mode", Ctx: CtxGlobal, Key: "alt+l"},
		{ID: ActThemeTerminal, Title: "Terminal theme", Ctx: CtxGlobal, Key: "<leader>`"},
		{ID: ActUpdate, Title: "Update", Ctx: CtxGlobal, Key: "<leader>0"},
		{ID: ActReloadConfig, Title: "Reload configuration", Ctx: CtxGlobal, Key: "<leader>>"},
		{ID: ActDiagnostics, Title: "Show diagnostics", Ctx: CtxGlobal, Key: "<leader>G"},
		{ID: ActToggleAnimations, Title: "Toggle animations", Ctx: CtxGlobal, Key: "alt+,"},
		{ID: ActToggleFileContext, Title: "Toggle file context", Ctx: CtxGlobal, Key: "alt+."},
		{ID: ActToggleDiffWrap, Title: "Toggle diff wrapping", Ctx: CtxGlobal, Key: "alt+/"},
		{ID: ActTogglePasteSummary, Title: "Toggle paste summary", Ctx: CtxGlobal, Key: "alt+\\"},
	})
}

// ToggleNouns names what each toggle action switches.
var ToggleNouns = map[Action]string{
	ActToggleAnimations:   "animations",
	ActToggleFileContext:  "file context",
	ActToggleDiffWrap:     "diff wrapping",
	ActTogglePasteSummary: "paste summary",
}

var toggles = struct {
	mu sync.RWMutex
	on map[Action]bool
}{on: map[Action]bool{}}

// SetToggleState records whether the setting of a toggle action is on, so the
// palette titles the action `Disable ...` or `Enable ...` (Requirement 21.124).
// Until a state is set the title stays `Toggle ...`.
func SetToggleState(a Action, on bool) {
	if _, ok := ToggleNouns[a]; !ok {
		return
	}
	toggles.mu.Lock()
	toggles.on[a] = on
	toggles.mu.Unlock()
}

// ToggleTitle returns the palette title of a toggle action given the setting.
func ToggleTitle(a Action, on bool) string {
	noun := ToggleNouns[a]
	if on {
		return "Disable " + noun
	}
	return "Enable " + noun
}

// displayTitle is the palette title of an action: the registry title, or the
// state-dependent title of a toggle.
func displayTitle(a Action, title string) string {
	if t, ok := dynamicTitle(a); ok {
		return t
	}
	if _, ok := ToggleNouns[a]; !ok {
		return title
	}
	toggles.mu.RLock()
	on, known := toggles.on[a]
	toggles.mu.RUnlock()
	if !known {
		return title
	}
	return ToggleTitle(a, on)
}
