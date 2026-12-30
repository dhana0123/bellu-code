package keys

// Action identifies something the user can run from a key or the palette.
type Action string

// Context decides where a binding is active.
type Context string

const (
	CtxGlobal  Context = "global"
	CtxHome    Context = "home"
	CtxSession Context = "session"
	CtxDialog  Context = "dialog"
)

// Action identifiers.
const (
	ActLeader        Action = "app.leader"
	ActPalette       Action = "app.palette"
	ActHome          Action = "app.home"
	ActSidebar       Action = "app.sidebar.toggle"
	ActSearch        Action = "app.search"
	ActStatus        Action = "app.status"
	ActHelp          Action = "app.help"
	ActExit          Action = "app.exit"
	ActCopy          Action = "app.copy"
	ActSessionNew    Action = "session.new"
	ActSessionList   Action = "session.list"
	ActUndo          Action = "session.undo"
	ActRedo          Action = "session.redo"
	ActCompact       Action = "session.compact"
	ActExport        Action = "session.export"
	ActInterrupt     Action = "session.interrupt"
	ActModelList     Action = "model.list"
	ActModelCycle    Action = "model.cycle_recent"
	ActModelCycleRev Action = "model.cycle_recent_reverse"
	ActAgentList     Action = "agent.list"
	ActAgentNext     Action = "agent.next"
	ActAgentPrev     Action = "agent.prev"
	ActThemeList     Action = "theme.list"
	ActSubmit        Action = "composer.submit"
	ActNewline       Action = "composer.newline"
	ActEditor        Action = "composer.editor"
	ActHistoryPrev   Action = "composer.history_prev"
	ActHistoryNext   Action = "composer.history_next"
	ActPageUp        Action = "timeline.page_up"
	ActPageDown      Action = "timeline.page_down"
	ActHalfPageUp    Action = "timeline.half_page_up"
	ActHalfPageDown  Action = "timeline.half_page_down"
	ActFirstMessage  Action = "timeline.first"
	ActLastMessage   Action = "timeline.last"
	ActToggleThink   Action = "view.toggle_thinking"
	ActToggleTools   Action = "view.toggle_tool_detail"
	ActToggleStamps  Action = "view.toggle_timestamps"
	ActDialogCancel  Action = "dialog.cancel"

	// Panels of the Session_View (Requirement 10.5) and the panel-close
	// shortcut of the terminal panel (Requirement 10.7).
	ActPanelChanges   Action = "panel.changes"
	ActPanelFiles     Action = "panel.files"
	ActPanelContext   Action = "panel.context"
	ActPanelTasks     Action = "panel.tasks"
	ActPanelQueue     Action = "panel.queue"
	ActPanelWorktrees Action = "panel.worktrees"
	ActPanelSchedules Action = "panel.schedules"
	ActPanelArtifacts Action = "panel.artifacts"
	ActPanelTerminal  Action = "panel.terminal"
	ActTerminalClose  Action = "panel.terminal_close"

	// Navigation destinations other than Home and Session (Requirement 10.1).
	ActGoProjects  Action = "nav.projects"
	ActGoCustomize Action = "nav.customize"
	ActGoSettings  Action = "nav.settings"
	ActGoFindings  Action = "nav.security_findings"
	ActGoBOM       Action = "nav.security_bom"
	ActGoScanners  Action = "nav.security_scanners"
)

const (
	// Extended parity (Requirement 20). ActToggleThink cycles the
	// Thinking_Mode (shown, collapsed, hidden).
	ActFind            Action = "find.open"
	ActJumpMessage     Action = "timeline.jump_message"
	ActNextUserMessage Action = "timeline.next_user_message"
	ActPrevUserMessage Action = "timeline.prev_user_message"
	ActLineUp          Action = "timeline.line_up"
	ActLineDown        Action = "timeline.line_down"
	ActFavoriteNext    Action = "model.favorite_next"
	ActFavoritePrev    Action = "model.favorite_prev"
	ActTabSlot1        Action = "tab.slot_1"
	ActTabSlot2        Action = "tab.slot_2"
	ActTabSlot3        Action = "tab.slot_3"
	ActTabSlot4        Action = "tab.slot_4"
	ActTabSlot5        Action = "tab.slot_5"
	ActTabSlot6        Action = "tab.slot_6"
	ActTabSlot7        Action = "tab.slot_7"
	ActTabSlot8        Action = "tab.slot_8"
	ActTabSlot9        Action = "tab.slot_9"
	ActTabSlot10       Action = "tab.slot_10"
	ActTabNext         Action = "tab.next"
	ActTabPrev         Action = "tab.prev"
	ActTabClose        Action = "tab.close"
	ActTabReopen       Action = "tab.reopen"
	ActStashPush       Action = "stash.push"
	ActStashList       Action = "stash.list"
	ActStashPop        Action = "stash.pop"
	ActTitleToggle     Action = "app.terminal_title.toggle"
	ActSuspend         Action = "app.suspend"
	ActOpenDocs        Action = "app.docs"
	ActCopySessionID   Action = "session.copy_id"
	ActCopyTranscript  Action = "session.copy_transcript"
	ActThemeModeToggle Action = "theme.toggle_mode"
	ActPermFullscreen  Action = "permission.fullscreen"
	ActSubagentPicker  Action = "session.subagents"
	ActErrorDetails    Action = "error.details"

	// Composer edit actions. The Composer maps them to its EditOp values.
	ActComposerRedo            Action = "composer.redo"
	ActComposerSelectAll       Action = "composer.select_all"
	ActComposerSelectLeft      Action = "composer.select_left"
	ActComposerSelectRight     Action = "composer.select_right"
	ActComposerSelectWordLeft  Action = "composer.select_word_left"
	ActComposerSelectWordRight Action = "composer.select_word_right"
	ActComposerSelectLineStart Action = "composer.select_line_start"
	ActComposerSelectLineEnd   Action = "composer.select_line_end"
	ActComposerBufferStart     Action = "composer.buffer_start"
	ActComposerBufferEnd       Action = "composer.buffer_end"
	ActComposerDeleteWordFwd   Action = "composer.delete_word_forward"
	ActComposerKillLineStart   Action = "composer.kill_to_line_start"
	ActProviderConnect         Action = "app.provider_connect"
	ActMCPList                 Action = "app.mcp_list"
)

// Info describes a registered action for the palette and help.
type Info struct {
	Action Action
	Title  string
}

// Registry lists every action in a fixed order: the built-in actions, then the
// groups added with RegisterGroup. The order decides which of two conflicting
// actions is "later".
func Registry() []Info {
	return append(baseRegistry(), extInfos()...)
}

// baseRegistry lists the built-in actions.
func baseRegistry() []Info {
	return []Info{
		{ActLeader, "Leader key"},
		{ActPalette, "Command palette"},
		{ActSubmit, "Submit prompt"},
		{ActNewline, "Insert newline"},
		{ActAgentNext, "Agent cycle"},
		{ActAgentPrev, "Agent cycle reverse"},
		{ActHistoryPrev, "Previous prompt"},
		{ActHistoryNext, "Next prompt"},
		{ActInterrupt, "Interrupt"},
		{ActDialogCancel, "Cancel dialog"},
		{ActPageUp, "Page up"},
		{ActPageDown, "Page down"},
		{ActHalfPageUp, "Half page up"},
		{ActHalfPageDown, "Half page down"},
		{ActFirstMessage, "First message"},
		{ActLastMessage, "Last message"},
		{ActSessionNew, "New session"},
		{ActSessionList, "Switch session"},
		{ActModelList, "Switch model"},
		{ActAgentList, "Switch agent"},
		{ActModelCycle, "Model cycle"},
		{ActModelCycleRev, "Model cycle reverse"},
		{ActThemeList, "Switch theme"},
		{ActStatus, "View status"},
		{ActHelp, "Help"},
		{ActUndo, "Undo previous message"},
		{ActRedo, "Redo"},
		{ActCompact, "Compact session"},
		{ActExport, "Export session transcript"},
		{ActEditor, "Open editor"},
		{ActSidebar, "Show or hide sidebar"},
		{ActHome, "Go home"},
		{ActSearch, "Search"},
		{ActToggleThink, "Toggle thinking blocks visibility"},
		{ActToggleTools, "Toggle tool detail"},
		{ActToggleStamps, "Toggle timestamps"},
		{ActExit, "Exit the app"},
		{ActCopy, "Copy selection"},
		{ActGoProjects, "Go to Projects"},
		{ActGoCustomize, "Go to Customize"},
		{ActGoSettings, "Open settings"},
		{ActGoFindings, "Go to Security Findings"},
		{ActGoBOM, "Go to Security BOM"},
		{ActGoScanners, "Go to Security Scanners"},
		{ActPanelChanges, "Panel: changed files and diffs"},
		{ActPanelFiles, "Panel: files"},
		{ActPanelContext, "Panel: context and token statistics"},
		{ActPanelTasks, "Panel: background tasks"},
		{ActPanelQueue, "View queued prompts"},
		{ActPanelWorktrees, "Panel: worktrees"},
		{ActPanelSchedules, "Panel: schedules"},
		{ActPanelArtifacts, "Panel: artifacts"},
		{ActPanelTerminal, "Panel: terminal"},
		{ActTerminalClose, "Close terminal panel"},
		{ActFind, "Find in session"},
		{ActJumpMessage, "Jump to message"},
		{ActNextUserMessage, "Next user message"},
		{ActPrevUserMessage, "Previous user message"},
		{ActLineUp, "Scroll up one line"},
		{ActLineDown, "Scroll down one line"},
		{ActFavoriteNext, "Favorite cycle"},
		{ActFavoritePrev, "Favorite cycle reverse"},
		{ActTabSlot1, "Switch to tab 1"},
		{ActTabSlot2, "Switch to tab 2"},
		{ActTabSlot3, "Switch to tab 3"},
		{ActTabSlot4, "Switch to tab 4"},
		{ActTabSlot5, "Switch to tab 5"},
		{ActTabSlot6, "Switch to tab 6"},
		{ActTabSlot7, "Switch to tab 7"},
		{ActTabSlot8, "Switch to tab 8"},
		{ActTabSlot9, "Switch to tab 9"},
		{ActTabSlot10, "Switch to tab 10"},
		{ActTabNext, "Next tab"},
		{ActTabPrev, "Previous tab"},
		{ActTabClose, "Close tab"},
		{ActTabReopen, "Reopen closed tab"},
		{ActStashPush, "Stash prompt"},
		{ActStashPop, "Stash pop"},
		{ActStashList, "Stash list"},
		{ActTitleToggle, "Toggle terminal title"},
		{ActSuspend, "Suspend terminal"},
		{ActOpenDocs, "Open docs"},
		{ActCopySessionID, "Copy session ID"},
		{ActCopyTranscript, "Copy session transcript"},
		{ActThemeModeToggle, "Switch to light or dark mode"},
		{ActPermFullscreen, "Toggle permission prompt fullscreen"},
		{ActSubagentPicker, "Toggle subagent picker"},
		{ActErrorDetails, "Error details"},
		{ActComposerRedo, "Redo prompt edit"},
		{ActComposerSelectAll, "Composer: select all"},
		{ActComposerSelectLeft, "Composer: select left"},
		{ActComposerSelectRight, "Composer: select right"},
		{ActComposerSelectWordLeft, "Composer: select word left"},
		{ActComposerSelectWordRight, "Composer: select word right"},
		{ActComposerSelectLineStart, "Composer: select to line start"},
		{ActComposerSelectLineEnd, "Composer: select to line end"},
		{ActComposerBufferStart, "Composer: go to buffer start"},
		{ActComposerBufferEnd, "Composer: go to buffer end"},
		{ActComposerDeleteWordFwd, "Composer: delete word forward"},
		{ActComposerKillLineStart, "Composer: kill to line start"},
		{ActProviderConnect, "Connect an integration"},
		{ActMCPList, "MCP servers"},
	}
}

// Known reports whether a is a registered action or a name of the reference
// configuration (see reference_actions.go).
func Known(a Action) bool {
	for _, i := range Registry() {
		if i.Action == a {
			return true
		}
	}
	return referenceName(a)
}

// Title returns the display name of a, or the id when unregistered.
func Title(a Action) string {
	for _, i := range Registry() {
		if i.Action == a {
			return i.Title
		}
	}
	return string(a)
}
