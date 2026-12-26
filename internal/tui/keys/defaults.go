package keys

// Binding attaches key sequences to an action in one context.
//
// Fallback bindings are extra context bindings for terminals that cannot
// report the primary key. They are not a second default: each action has
// exactly one non-fallback binding with exactly one sequence (12.3). User
// overrides replace the primary binding only.
type Binding struct {
	Action   Action
	Seqs     []KeySeq
	Ctx      Context
	Fallback bool
}

func mustSeq(s string) KeySeq {
	q, err := ParseSeq(s)
	if err != nil {
		panic("keys: bad default " + s + ": " + err.Error())
	}
	return q
}

func def(a Action, ctx Context, key string) Binding {
	return Binding{Action: a, Ctx: ctx, Seqs: []KeySeq{mustSeq(key)}}
}

func fallback(a Action, ctx Context, key string) Binding {
	b := def(a, ctx, key)
	b.Fallback = true
	return b
}

// Choices for Requirement 20 (no default collides with an earlier one):
//   - Every free lower-case leader letter was already taken, so new leader
//     sequences use upper-case letters, digits, brackets, punctuation and
//     arrow keys. Tab slots are <leader> 1-9, tab next/prev are <leader>
//     right/left, the subagent picker is <leader> down.
//   - The thinking-mode cycle reuses ActToggleThink (<leader>k).
//   - Line scroll follows the reference (ctrl+alt+y / ctrl+alt+e), the
//     permission fullscreen toggle is ctrl+f.
//   - Suspend is <leader> ctrl+z, not plain ctrl+z, so the Composer keeps
//     ctrl+z for undo.
//   - Composer edit actions use the Composer's own chords, except kill to
//     line start (alt+u): ctrl+u is half-page-up in the Session_View and
//     would shadow it there. Redo has ctrl+shift+z as a fallback and delete
//     word forward has ctrl+delete, for terminals that report them.

// Defaults returns the default bindings in registry order, followed by the
// documented fallbacks.
func Defaults() []Binding {
	d := []Binding{
		def(ActLeader, CtxGlobal, "ctrl+x"),
		def(ActPalette, CtxGlobal, "ctrl+p"),
		def(ActSubmit, CtxGlobal, "enter"),
		def(ActNewline, CtxGlobal, "shift+enter"),
		def(ActAgentNext, CtxGlobal, "tab"),
		def(ActAgentPrev, CtxGlobal, "shift+tab"),
		def(ActHistoryPrev, CtxGlobal, "up"),
		def(ActHistoryNext, CtxGlobal, "down"),
		def(ActInterrupt, CtxSession, "esc"),
		def(ActDialogCancel, CtxDialog, "esc"),
		def(ActPageUp, CtxSession, "pgup"),
		def(ActPageDown, CtxSession, "pgdn"),
		def(ActHalfPageUp, CtxSession, "ctrl+u"),
		def(ActHalfPageDown, CtxSession, "ctrl+d"),
		def(ActFirstMessage, CtxSession, "home"),
		def(ActLastMessage, CtxSession, "end"),
		def(ActSessionNew, CtxGlobal, "<leader>n"),
		def(ActSessionList, CtxGlobal, "<leader>l"),
		def(ActModelList, CtxGlobal, "<leader>m"),
		def(ActAgentList, CtxGlobal, "<leader>a"),
		def(ActModelCycle, CtxGlobal, "<leader>M"),
		def(ActModelCycleRev, CtxGlobal, "<leader>N"),
		def(ActThemeList, CtxGlobal, "<leader>t"),
		def(ActStatus, CtxGlobal, "<leader>s"),
		def(ActHelp, CtxGlobal, "<leader>h"),
		def(ActUndo, CtxSession, "<leader>u"),
		def(ActRedo, CtxSession, "<leader>r"),
		def(ActCompact, CtxSession, "<leader>c"),
		def(ActExport, CtxSession, "<leader>x"),
		def(ActEditor, CtxGlobal, "<leader>e"),
		def(ActSidebar, CtxSession, "<leader>b"),
		def(ActHome, CtxGlobal, "<leader>g"),
		def(ActSearch, CtxGlobal, "<leader>/"),
		def(ActToggleThink, CtxSession, "<leader>k"),
		def(ActToggleTools, CtxSession, "<leader>o"),
		def(ActToggleStamps, CtxSession, "<leader>i"),
		def(ActExit, CtxGlobal, "<leader>q"),
		def(ActCopy, CtxGlobal, "ctrl+shift+c"),
		def(ActGoProjects, CtxGlobal, "<leader>P"),
		def(ActGoCustomize, CtxGlobal, "<leader>C"),
		def(ActGoSettings, CtxGlobal, "<leader>S"),
		def(ActGoFindings, CtxGlobal, "<leader>F"),
		def(ActGoBOM, CtxGlobal, "<leader>B"),
		def(ActGoScanners, CtxGlobal, "<leader>D"),
		def(ActPanelChanges, CtxSession, "<leader>d"),
		def(ActPanelFiles, CtxSession, "<leader>f"),
		def(ActPanelContext, CtxSession, "<leader>p"),
		def(ActPanelTasks, CtxSession, "<leader>j"),
		def(ActPanelQueue, CtxSession, "<leader>Q"),
		def(ActPanelWorktrees, CtxSession, "<leader>w"),
		def(ActPanelSchedules, CtxSession, "<leader>z"),
		def(ActPanelArtifacts, CtxSession, "<leader>v"),
		def(ActPanelTerminal, CtxSession, "<leader>T"),
		def(ActTerminalClose, CtxDialog, "ctrl+]"),
		// Extended parity (Requirement 20).
		def(ActFind, CtxSession, "<leader>?"),
		def(ActJumpMessage, CtxSession, "<leader>J"),
		def(ActNextUserMessage, CtxSession, "<leader>]"),
		def(ActPrevUserMessage, CtxSession, "<leader>["),
		def(ActLineUp, CtxSession, "ctrl+alt+y"),
		def(ActLineDown, CtxSession, "ctrl+alt+e"),
		def(ActFavoriteNext, CtxGlobal, "<leader>."),
		def(ActFavoritePrev, CtxGlobal, "<leader>,"),
		def(ActTabSlot1, CtxGlobal, "<leader>1"),
		def(ActTabSlot2, CtxGlobal, "<leader>2"),
		def(ActTabSlot3, CtxGlobal, "<leader>3"),
		def(ActTabSlot4, CtxGlobal, "<leader>4"),
		def(ActTabSlot5, CtxGlobal, "<leader>5"),
		def(ActTabSlot6, CtxGlobal, "<leader>6"),
		def(ActTabSlot7, CtxGlobal, "<leader>7"),
		def(ActTabSlot8, CtxGlobal, "<leader>8"),
		def(ActTabSlot9, CtxGlobal, "<leader>9"),
		def(ActTabNext, CtxGlobal, "<leader>right"),
		def(ActTabPrev, CtxGlobal, "<leader>left"),
		def(ActTabClose, CtxGlobal, "<leader>W"),
		def(ActTabReopen, CtxGlobal, "<leader>R"),
		def(ActStashPush, CtxGlobal, "<leader>Z"),
		def(ActStashList, CtxGlobal, "<leader>L"),
		def(ActTitleToggle, CtxGlobal, "<leader>E"),
		def(ActSuspend, CtxGlobal, "<leader>ctrl+z"),
		def(ActOpenDocs, CtxGlobal, "<leader>H"),
		def(ActCopySessionID, CtxSession, "<leader>I"),
		def(ActCopyTranscript, CtxSession, "<leader>Y"),
		def(ActThemeModeToggle, CtxGlobal, "<leader>A"),
		def(ActPermFullscreen, CtxSession, "ctrl+f"),
		def(ActSubagentPicker, CtxSession, "<leader>down"),
		def(ActErrorDetails, CtxSession, "<leader>!"),
		def(ActProviderConnect, CtxGlobal, "<leader>@"),
		def(ActMCPList, CtxGlobal, "<leader>#"),
		def(ActComposerRedo, CtxGlobal, "ctrl+y"),
		def(ActComposerSelectAll, CtxGlobal, "ctrl+a"),
		def(ActComposerSelectLeft, CtxGlobal, "shift+left"),
		def(ActComposerSelectRight, CtxGlobal, "shift+right"),
		def(ActComposerSelectWordLeft, CtxGlobal, "ctrl+shift+left"),
		def(ActComposerSelectWordRight, CtxGlobal, "ctrl+shift+right"),
		def(ActComposerSelectLineStart, CtxGlobal, "shift+home"),
		def(ActComposerSelectLineEnd, CtxGlobal, "shift+end"),
		def(ActComposerBufferStart, CtxGlobal, "ctrl+home"),
		def(ActComposerBufferEnd, CtxGlobal, "ctrl+end"),
		def(ActComposerDeleteWordFwd, CtxGlobal, "alt+d"),
		def(ActComposerKillLineStart, CtxGlobal, "alt+u"),
	}
	d = append(d, extBindings()...)
	return append(d,
		fallback(ActNewline, CtxGlobal, "ctrl+j"),
		fallback(ActCopy, CtxGlobal, "<leader>y"),
		fallback(ActComposerRedo, CtxGlobal, "ctrl+shift+z"),
		fallback(ActComposerDeleteWordFwd, CtxGlobal, "ctrl+delete"),
	)
}
