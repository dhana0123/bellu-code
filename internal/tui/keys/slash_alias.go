package keys

import "strings"

// SlashAlias is a TUI-local slash command that runs a Command_Palette action
// (Requirement 5.1). The Core knows nothing of it (Requirement 5.2). When the
// Core offers a command of the same name, the Core command wins (Deviation
// D13). There is no `/usage` because the TUI omits View usage (Requirement
// 5.5).
type SlashAlias struct {
	// Name is the text after the slash.
	Name string
	// Action is the palette action the alias runs.
	Action Action
}

// slashAliasNames lists each action with its names; the first name is the main
// one, the others are alternatives.
var slashAliasNames = []struct {
	action Action
	names  []string
}{
	{ActSessionList, []string{"sessions", "resume", "continue"}},
	{ActSessionNew, []string{"new"}},
	{ActSessionClear, []string{"clear"}},
	{ActOpenRecent, []string{"open", "projects"}},
	{ActModelList, []string{"models"}},
	{ActAgentList, []string{"agents"}},
	{ActMCPList, []string{"mcps"}},
	{ActVariantList, []string{"variants", "thinking", "effort"}},
	{ActProviderConnect, []string{"connect", "login", "auth"}},
	{ActGoSettings, []string{"settings"}},
	{ActStatus, []string{"status"}},
	{ActUpdate, []string{"update"}},
	{ActReloadConfig, []string{"reload"}},
	{ActDebugInfo, []string{"debug"}},
	{ActThemeList, []string{"themes"}},
	{ActHelp, []string{"help"}},
	{ActExit, []string{"exit", "quit", "q"}},
	{ActSessionRename, []string{"rename"}},
	{ActJumpMessage, []string{"timeline"}},
	{ActFind, []string{"find"}},
	{ActForkDialog, []string{"fork"}},
	{ActCompact, []string{"compact"}},
	{ActUndo, []string{"undo"}},
	{ActRedo, []string{"redo"}},
	{ActCopyLastAssistant, []string{"copy"}},
	{ActExport, []string{"export"}},
	{ActEditor, []string{"editor"}},
	{ActSkillPicker, []string{"skills"}},
	{ActWorkspaces, []string{"worktrees"}},
	{ActWorkingDirectory, []string{"cd"}},
	{ActDiffOpen, []string{"diff"}},
	{ActRouteStats, []string{"stats"}},
	{ActTerminalToggle, []string{"terminal"}},
}

// SlashAliases returns every alias, in list order.
func SlashAliases() []SlashAlias {
	var out []SlashAlias
	for _, e := range slashAliasNames {
		for _, n := range e.names {
			out = append(out, SlashAlias{Name: n, Action: e.action})
		}
	}
	return out
}

// SlashAliasAction returns the action of the alias called name (without the
// slash, case-insensitive).
func SlashAliasAction(name string) (Action, bool) {
	name = strings.ToLower(name)
	for _, e := range slashAliasNames {
		for _, n := range e.names {
			if n == name {
				return e.action, true
			}
		}
	}
	return "", false
}

// SlashAliasDetail is the description shown beside an alias in the
// autocomplete list: the palette title of its action.
func SlashAliasDetail(a SlashAlias) string {
	for _, i := range Registry() {
		if i.Action == a.Action {
			return i.Title
		}
	}
	return ""
}
