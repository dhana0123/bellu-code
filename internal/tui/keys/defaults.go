package keys

import (
	"fmt"
	"runtime"
)

// Binding attaches the default Chord_List of one action to one context.
//
// Seqs is the whole Chord_List: every chord in it runs the action
// (Requirement 2.1, 2.2). A Chord_List may be empty: the action then has no
// default chord, stays reachable from the Command_Palette, and a user binding
// still applies (Requirement 3.3). A user override replaces the whole list of
// the action and never merges with it (Requirement 2.3).
type Binding struct {
	Action Action
	Seqs   []KeySeq
	Ctx    Context
}

func mustSeq(s string) KeySeq {
	q, err := ParseSeq(s)
	if err != nil {
		panic("keys: bad default " + s + ": " + err.Error())
	}
	return q
}

func def(a Action, ctx Context, keys ...string) Binding {
	b := Binding{Action: a, Ctx: ctx, Seqs: make([]KeySeq, 0, len(keys))}
	for _, k := range keys {
		b.Seqs = append(b.Seqs, mustSeq(k))
	}
	return b
}

// suspendAvailable reports whether the platform can suspend the process. Where
// it cannot, ctrl+z is the Composer's undo chord (Requirement 1.8).
var suspendAvailable = runtime.GOOS != "windows"

// The default Chord_Lists follow the reference TUI (Requirements 1 to 3 of
// the spec tui-reference-consistency). Decisions:
//   - Actions that only Bellu has, and actions the reference TUI reaches only
//     from its command palette, have an empty Chord_List. Copy selection keeps
//     ctrl+shift+c (terminal convention).
//   - A chord that the reference TUI gives to two actions in different places
//     (ctrl+c, ctrl+d, ctrl+p, ctrl+f, up, down) is bound to one action in the
//     global context and to the contextual action in the Home and Session
//     contexts; the root falls back from the contextual action to the global
//     one when the context does not apply (see app.sharedChord).
//   - The plain editing keys left, right and backspace stay implicit in the
//     Composer; they are not bound as actions.
//   - The visual-line chords (alt+a, alt+e) act on the logical line because
//     the Composer buffer keeps no wrap information.

// composerCtxs are the contexts where the Composer holds text input.
var composerCtxs = []Context{CtxHome, CtxSession}

// Defaults returns the default bindings in registry order. Every registered
// action has one binding per context it applies in, with its Chord_List.
func Defaults() []Binding {
	d := []Binding{
		def(ActLeader, CtxGlobal, "ctrl+x"),
		def(ActPalette, CtxGlobal, "ctrl+p", "ctrl+shift+p", "super+k"),
		def(ActSubmit, CtxGlobal, "return"),
		def(ActNewline, CtxGlobal, "shift+return", "ctrl+return", "alt+return", "ctrl+j"),
		def(ActAgentNext, CtxGlobal, "shift+tab"),
		def(ActAgentPrev, CtxGlobal),
		def(ActHistoryPrev, CtxGlobal, "up"),
		def(ActHistoryNext, CtxGlobal, "down"),
		def(ActInterrupt, CtxSession, "escape"),
		def(ActDialogCancel, CtxDialog, "escape"),
		def(ActPageUp, CtxSession, "pageup", "ctrl+alt+b"),
		def(ActPageDown, CtxSession, "pagedown", "ctrl+alt+f"),
		def(ActHalfPageUp, CtxSession, "ctrl+alt+u"),
		def(ActHalfPageDown, CtxSession, "ctrl+alt+d"),
		def(ActFirstMessage, CtxSession, "ctrl+g", "home", "alt+home"),
		def(ActLastMessage, CtxSession, "ctrl+alt+g", "end"),
		def(ActSessionNew, CtxGlobal, "<leader>n", "alt+1"),
		def(ActSessionList, CtxGlobal, "<leader>l"),
		def(ActModelList, CtxGlobal, "<leader>m"),
		def(ActAgentList, CtxGlobal, "<leader>a"),
		def(ActModelCycle, CtxGlobal, "f2"),
		def(ActModelCycleRev, CtxGlobal, "shift+f2"),
		def(ActThemeList, CtxGlobal),
		def(ActStatus, CtxGlobal, "<leader>s"),
		def(ActHelp, CtxGlobal),
		def(ActUndo, CtxSession, "<leader>u"),
		def(ActRedo, CtxSession, "<leader>r"),
		def(ActCompact, CtxSession, "<leader>c"),
		def(ActExport, CtxSession, "<leader>x"),
		def(ActEditor, CtxGlobal, "<leader>e"),
		def(ActSidebar, CtxSession, "ctrl+s", "<leader>b"),
		def(ActSidebar, CtxHome, "ctrl+s"),
		def(ActHome, CtxGlobal),
		def(ActSearch, CtxGlobal),
		def(ActToggleThink, CtxSession),
		def(ActToggleTools, CtxSession),
		def(ActToggleStamps, CtxSession),
		def(ActExit, CtxGlobal, "ctrl+c", "ctrl+d", "<leader>q"),
		def(ActCopy, CtxGlobal, "ctrl+shift+c"),
		def(ActGoProjects, CtxGlobal),
		def(ActGoCustomize, CtxGlobal, "alt+5"),
		def(ActGoSettings, CtxGlobal),
		def(ActGoFindings, CtxGlobal, "alt+2"),
		def(ActGoBOM, CtxGlobal, "alt+4"),
		def(ActGoScanners, CtxGlobal, "alt+3"),
		def(ActPanelChanges, CtxSession),
		def(ActPanelFiles, CtxSession),
		def(ActPanelContext, CtxSession),
		def(ActPanelTasks, CtxSession),
		def(ActPanelQueue, CtxSession),
		def(ActPanelWorktrees, CtxSession),
		def(ActPanelSchedules, CtxSession),
		def(ActPanelArtifacts, CtxSession),
		def(ActPanelTerminal, CtxSession),
		def(ActTerminalClose, CtxDialog, "ctrl+]"),
		// Extended parity.
		def(ActFind, CtxSession, "<leader>f", "super+f"),
		def(ActJumpMessage, CtxSession, "<leader>g"),
		def(ActNextUserMessage, CtxSession, "super+alt+]"),
		def(ActPrevUserMessage, CtxSession, "super+alt+["),
		def(ActLineUp, CtxSession, "ctrl+alt+y"),
		def(ActLineDown, CtxSession, "ctrl+alt+e"),
		def(ActFavoriteNext, CtxGlobal),
		def(ActFavoritePrev, CtxGlobal),
	}
	for i, slot := range tabSlotActions {
		n := (i + 1) % 10 // slot 10 is the digit 0
		d = append(d, def(slot, CtxGlobal, fmt.Sprintf("<leader>%d", n), fmt.Sprintf("ctrl+%d", n)))
	}
	d = append(d,
		def(ActTabNext, CtxGlobal, "ctrl+tab", "alt+down"),
		def(ActTabPrev, CtxGlobal, "ctrl+shift+tab", "alt+up"),
		def(ActTabClose, CtxGlobal, "alt+w", "<leader>w"),
		def(ActTabReopen, CtxGlobal, "ctrl+shift+t"),
		def(ActStashPush, CtxGlobal),
		def(ActStashPop, CtxGlobal),
		def(ActStashList, CtxGlobal),
		def(ActTitleToggle, CtxGlobal),
		def(ActSuspend, CtxGlobal, suspendChords()...),
		def(ActOpenDocs, CtxGlobal),
		def(ActCopySessionID, CtxSession),
		def(ActCopyTranscript, CtxSession),
		def(ActThemeModeToggle, CtxGlobal),
		def(ActPermFullscreen, CtxSession, "ctrl+f"),
		def(ActSubagentPicker, CtxSession, "down"),
		def(ActErrorDetails, CtxSession),
		def(ActProviderConnect, CtxGlobal),
		def(ActMCPList, CtxGlobal),
	)
	// Composer editing chords.
	for _, e := range []struct {
		a    Action
		keys []string
	}{
		{ActComposerRedo, []string{"ctrl+.", "super+shift+z"}},
		{ActComposerSelectAll, []string{"super+a"}},
		{ActComposerSelectLeft, []string{"shift+left"}},
		{ActComposerSelectRight, []string{"shift+right"}},
		{ActComposerSelectWordLeft, []string{"alt+shift+b", "alt+shift+left"}},
		{ActComposerSelectWordRight, []string{"alt+shift+f", "alt+shift+right"}},
		{ActComposerSelectLineStart, []string{"ctrl+shift+a"}},
		{ActComposerSelectLineEnd, []string{"ctrl+shift+e"}},
		{ActComposerBufferStart, nil},
		{ActComposerBufferEnd, nil},
		{ActComposerDeleteWordFwd, []string{"alt+d", "alt+delete", "ctrl+delete"}},
		{ActComposerKillLineStart, []string{"ctrl+u"}},
	} {
		d = append(d, def(e.a, CtxGlobal, e.keys...))
	}
	d = append(d, extBindings()...)
	if !suspendAvailable {
		for i := range d {
			if d[i].Action == ActComposerUndo {
				d[i].Seqs = append(d[i].Seqs, mustSeq("ctrl+z"))
			}
		}
	}
	return d
}

// tabSlotActions lists the tab slot actions in order; slot 10 is last.
var tabSlotActions = []Action{ActTabSlot1, ActTabSlot2, ActTabSlot3, ActTabSlot4, ActTabSlot5,
	ActTabSlot6, ActTabSlot7, ActTabSlot8, ActTabSlot9, ActTabSlot10}

func suspendChords() []string {
	if suspendAvailable {
		return []string{"ctrl+z"}
	}
	return nil
}
