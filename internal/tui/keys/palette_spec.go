package keys

import (
	"strings"
	"sync"
)

// Palette groups, in display order. Suggested shows only while the search is
// empty; Bellu is last (Requirement 4.5, 4.14).
const (
	GroupSuggested   = "Suggested"
	GroupSession     = "Session"
	GroupAgent       = "Agent"
	GroupIntegration = "Integration"
	GroupSystem      = "System"
	GroupPrompt      = "Prompt"
	GroupVCS         = "VCS"
	GroupBellu       = "Bellu"
)

// paletteGroups lists the group names in display order.
var paletteGroups = []string{GroupSession, GroupAgent, GroupIntegration, GroupSystem, GroupPrompt, GroupVCS, GroupBellu}

// paletteSpec is the Command_Palette: the actions of each group in the order
// of the reference (changes table section C). The title of a row is the
// registry title of its action. An action that no group lists stays out of the
// palette, so scroll, line, page, message-navigation, input-editing,
// diff-internal and terminal-pane-internal actions are hidden (Requirement
// 4.2). The Bellu group holds the actions without a reference counterpart
// (Deviation D7).
var paletteSpec = map[string][]Action{
	GroupSession: {
		ActSessionList, ActSessionNew, ActSessionClear, ActOpenRecent, ActSessionRename, ActJumpMessage,
		ActFind, ActForkDialog, ActCompact, ActUndo, ActRedo, ActCopyLastAssistant, ActCopySessionID,
		ActCopyTranscript, ActExport,
		// Tabs: shown while tabs are on; the slots are always listed and
		// retitled while tabs are off (Requirements 4.11, 4.12).
		ActTabNext, ActTabPrev, ActTabUnreadNext, ActTabUnreadPrev, ActTabClose, ActTabReopen,
		ActTabSlot1, ActTabSlot2, ActTabSlot3, ActTabSlot4, ActTabSlot5, ActTabSlot6, ActTabSlot7, ActTabSlot8,
		ActTabSlot9, ActTabSlot10,
		// Session-view toggles, then the rows that stand in for a `super`
		// chord (Requirement 1.9).
		ActToggleScrollbar, ActToggleActivity, ActVerbosityCycle, ActToggleCompaction, ActToggleThink,
		ActSubagentPicker, ActViewMedia, ActPanelQueue, ActBackToParent,
		ActNextUserMessage, ActPrevUserMessage,
		ActPaneFocusLeft, ActPaneFocusRight, ActSidebar, ActTerminalToggle, ActTerminalSelect, ActTerminalHide,
		ActTerminalNew,
	},
	GroupAgent: {
		ActModelList, ActModelCycle, ActModelCycleRev, ActFavoriteNext, ActFavoritePrev, ActAgentList, ActMCPList,
		ActAgentNext, ActVariantCycle, ActVariantList, ActAgentPrev,
	},
	GroupIntegration: {ActProviderConnect, ActIntelConnect, ActIntelOwnGraph},
	GroupSystem: {
		ActGoSettings, ActStatus, ActUpdate, ActReloadConfig, ActDebugInfo, ActThemeList, ActThemeModeToggle,
		ActThemeLock, ActHelp, ActOpenDocs, ActExit, ActSuspend, ActTitleToggle, ActToggleAnimations,
		ActToggleFileContext, ActToggleDiffWrap, ActTogglePasteSummary,
	},
	GroupPrompt: {
		ActComposerClear, ActComposerQueue, ActEditor, ActSkillPicker, ActStashPush, ActStashPop, ActStashList,
		ActWorkingDirectory, ActWorkspaces, ActComposerUndo, ActComposerRedo,
	},
	GroupVCS: {ActDiffOpen},
	GroupBellu: {
		ActGoProjects, ActGoCustomize, ActGoFindings, ActGoBOM, ActGoScanners,
		ActPanelFiles, ActPanelContext, ActPanelTasks, ActPanelWorktrees, ActPanelSchedules, ActPanelArtifacts,
		ActPanelChanges, ActPanelTerminal, ActJobsShow, ActCycleTurnSummary, ActToggleTPS, ActShowScriptDetails, ActGoToError,
		ActGoToRequest, ActRouteGallery, ActRouteStats, ActHome, ActSubmitScrollToggle, ActThemeTerminal,
		ActDiagnostics, ActErrorDetails, ActShellOutput, ActToggleMarkdownSource, ActTodosClearCompleted,
		ActTodosShowCompleted, ActWorktreeCreate, ActMoveDraft, ActMigrationNote,
		ActWhichKeyToggle, ActWhichKeyLayout, ActWhichKeyPending,
	},
}

// tabActions are the rows of the tab strip. While tabs are off they leave the
// palette, except the numbered slots (Requirement 4.11, 4.12).
var tabActions = map[Action]bool{
	ActTabNext: true, ActTabPrev: true, ActTabUnreadNext: true, ActTabUnreadPrev: true,
	ActTabClose: true, ActTabReopen: true,
}

// tabSlots lists the numbered slot actions.
var tabSlots = []Action{ActTabSlot1, ActTabSlot2, ActTabSlot3, ActTabSlot4, ActTabSlot5, ActTabSlot6,
	ActTabSlot7, ActTabSlot8, ActTabSlot9, ActTabSlot10}

// PaletteState is what the palette needs to know about the application.
// The app sets it with SetPaletteState before it opens the palette.
type PaletteState struct {
	// TabsOn is true while the tab strip shows.
	TabsOn bool
	// HasSessions is true when at least one session exists.
	HasSessions bool
	// InSession is true on the session screen.
	InSession bool
	// NoProvider is true when no provider is connected.
	NoProvider bool
}

var palState = struct {
	mu sync.RWMutex
	s  PaletteState
}{s: PaletteState{TabsOn: true}}

// SetPaletteState records the state the palette rows depend on.
func SetPaletteState(s PaletteState) {
	palState.mu.Lock()
	palState.s = s
	palState.mu.Unlock()
}

func paletteState() PaletteState {
	palState.mu.RLock()
	defer palState.mu.RUnlock()
	return palState.s
}

// suggested lists the Suggested_Group rows whose condition holds
// (Requirement 4.3).
func suggested(s PaletteState) []Action {
	// Connect to Bellu Intel always comes first, as on the Web_App.
	out := []Action{ActIntelConnect}
	if s.HasSessions {
		out = append(out, ActSessionList)
	}
	if s.InSession {
		out = append(out, ActSessionNew)
	}
	out = append(out, ActModelList)
	if s.NoProvider {
		out = append(out, ActProviderConnect)
	}
	return append(out, ActGoSettings, ActStatus)
}

// Setting is one row of the Settings_Dialog; the palette lists it while a
// search is active and selecting it opens the settings (Requirement 4.15).
type Setting struct {
	ID       string
	Title    string
	Category string
}

// Settings lists the settings by category, in dialog order.
var Settings = []Setting{
	{"thinking", "Thinking blocks", "Appearance"},
	{"verbosity", "Verbosity", "Appearance"},
	{"transcript_images", "Transcript images", "Appearance"},
	{"animations", "Animations", "Appearance"},
	{"scrollbar", "Session scrollbar", "Appearance"},
	{"tps", "Tokens per second", "Appearance"},
	{"new_session_location", "New session location", "Session"},
	{"tabs_mode", "Tabs mode", "Tabs"},
	{"tabs_scope", "Tabs scope", "Tabs"},
	{"tabs_layout", "Tabs layout", "Tabs"},
	{"tabs_indicators", "Tab indicators", "Tabs"},
	{"diff_layout", "Diff layout", "Diffs"},
	{"diff_wrap", "Diff wrapping", "Diffs"},
	{"file_context", "Editor context", "Input"},
	{"paste_summary", "Paste summary", "Input"},
	{"leader_timeout", "Leader timeout", "Input"},
	{"scroll_acceleration", "Scroll acceleration", "Input"},
	{"attention_sound", "Alert sounds", "Alerts"},
	{"attention_volume", "Alert volume", "Alerts"},
	{"terminal_title", "Terminal title", "Terminal"},
}

// settingPrefix marks the action value of a settings row.
const settingPrefix = "setting:"

// SettingAction is the action value of the palette row of a setting.
func SettingAction(id string) Action { return Action(settingPrefix + id) }

// SettingID returns the setting a palette row opens; ok is false for a normal
// action.
func SettingID(a Action) (string, bool) {
	id, ok := strings.CutPrefix(string(a), settingPrefix)
	return id, ok
}
