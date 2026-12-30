package keys

import (
	"sort"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/parity"
)

// The reference TUI configures its keybindings by action name. Every name in
// parity/reference_actions.json is accepted in the Bellu configuration
// (Requirement 21.98) and takes one of three forms:
//
//   - native: the name is also the id of a Bellu action;
//   - alias: the name stands for a Bellu action with another id, and a binding
//     for the name binds that action;
//   - unavailable: the capability does not exist in Bellu Code. A binding for
//     the name is accepted and answers with an info toast (Requirement 21.99).
//     Unavailable actions are not in Registry, so neither the Command_Palette
//     nor the help dialog lists them.

// refAlias maps a reference name to the Bellu action that does the same.
var refAlias = map[string]Action{
	"command.palette.show":          ActPalette,
	"help.show":                     ActHelp,
	"docs.open":                     ActOpenDocs,
	"prompt.editor":                 ActEditor,
	"theme.switch":                  ActThemeList,
	"theme.switch_mode":             ActThemeModeToggle,
	"session.sidebar.toggle":        ActSidebar,
	"pane.focus.left":               ActPaneFocusLeft,
	"pane.focus.right":              ActPaneFocusRight,
	"session.copy":                  ActCopyTranscript,
	"session.copy.id":               ActCopySessionID,
	"session.find":                  ActFind,
	"session.child.first":           ActSubagentPicker,
	"session.page.up":               ActPageUp,
	"session.page.down":             ActPageDown,
	"session.line.up":               ActLineUp,
	"session.line.down":             ActLineDown,
	"session.half.page.up":          ActHalfPageUp,
	"session.half.page.down":        ActHalfPageDown,
	"session.first":                 ActFirstMessage,
	"session.last":                  ActLastMessage,
	"session.message.user.next":     ActNextUserMessage,
	"session.message.user.previous": ActPrevUserMessage,
	"session.toggle.thinking":       ActToggleThink,
	"session.tab.next":              ActTabNext,
	"session.tab.previous":          ActTabPrev,
	"session.tab.close":             ActTabClose,
	"session.tab.reopen":            ActTabReopen,
	"session.tab.history.back":      "tab.history_back",
	"session.tab.history.forward":   "tab.history_forward",
	"session.tab.next_unread":       "tab.unread_next",
	"session.tab.previous_unread":   "tab.unread_prev",
	"session.tab.select.1":          ActTabSlot1,
	"session.tab.select.2":          ActTabSlot2,
	"session.tab.select.3":          ActTabSlot3,
	"session.tab.select.4":          ActTabSlot4,
	"session.tab.select.5":          ActTabSlot5,
	"session.tab.select.6":          ActTabSlot6,
	"session.tab.select.7":          ActTabSlot7,
	"session.tab.select.8":          ActTabSlot8,
	"session.tab.select.9":          ActTabSlot9,
	"session.tab.select.10":         ActTabSlot10,
	"messages.copy":                 ActCopyLastAssistant,
	"input.undo":                    ActComposerUndo,
	"input.move.left":               ActComposerMoveLeft,
	"input.move.right":              ActComposerMoveRight,
	"input.line.home":               ActComposerLineHome,
	"input.line.end":                ActComposerLineEnd,
	"input.visual.line.home":        ActComposerVisualLineHome,
	"input.visual.line.end":         ActComposerVisualLineEnd,
	"input.select.visual.line.home": ActComposerSelectVisualLineHome,
	"input.select.visual.line.end":  ActComposerSelectVisualLineEnd,
	"input.select.buffer.home":      ActComposerSelectBufferStart,
	"input.select.buffer.end":       ActComposerSelectBufferEnd,
	"input.select.up":               ActComposerSelectUp,
	"input.select.down":             ActComposerSelectDown,
	"input.delete.line":             ActComposerDeleteLine,
	"input.delete.to.line.end":      ActComposerDeleteLineEnd,
	"input.delete":                  ActComposerDeleteChar,
	"input.delete.word.backward":    ActComposerDeleteWordBack,
	"input.word.forward":            ActComposerWordForward,
	"input.word.backward":           ActComposerWordBack,
	"prompt.autocomplete.complete":  ActAutocompleteComplete,
	"prompt.autocomplete.prev":      ActAutocompletePrev,
	"prompt.autocomplete.next":      ActAutocompleteNext,
	"session.fork":                  "session.fork_dialog",
	"session.move":                  "workspace.list",
	"dialog.move_session.new":       "workspace.create",
	"open.menu":                     "dialog.open_recent",
	"prompt.stash":                  ActStashPush,
	"prompt.stash.list":             ActStashList,
	"prompt.submit":                 ActSubmit,
	"prompt.queue":                  "composer.queue",
	"prompt.clear":                  "composer.clear",
	"prompt.paste":                  "composer.paste",
	"prompt.skills":                 "skill.picker",
	"prompt.history.previous":       ActHistoryPrev,
	"prompt.history.next":           ActHistoryNext,
	"model.cycle_favorite":          ActFavoriteNext,
	"model.cycle_favorite_reverse":  ActFavoritePrev,
	"mcp.list":                      ActMCPList,
	"provider.connect":              ActProviderConnect,
	"agent.cycle":                   ActAgentNext,
	"agent.cycle.reverse":           ActAgentPrev,
	"permission.prompt.fullscreen":  ActPermFullscreen,
	"terminal.suspend":              ActSuspend,
	"terminal.title.toggle":         ActTitleToggle,
	"terminal.toggle":               "panel.terminal_toggle",
	"terminal.select":               "panel.terminal_select",
	"terminal.close":                "panel.terminal_hide",
	"product.status":                ActStatus,
	"input.submit":                  ActSubmit,
	"input.newline":                 ActNewline,
	"input.redo":                    ActComposerRedo,
	"input.select.all":              ActComposerSelectAll,
	"input.select.left":             ActComposerSelectLeft,
	"input.select.right":            ActComposerSelectRight,
	"input.select.word.forward":     ActComposerSelectWordRight,
	"input.select.word.backward":    ActComposerSelectWordLeft,
	"input.select.line.home":        ActComposerSelectLineStart,
	"input.select.line.end":         ActComposerSelectLineEnd,
	"input.buffer.home":             ActComposerBufferStart,
	"input.buffer.end":              ActComposerBufferEnd,
	"input.delete.word.forward":     ActComposerDeleteWordFwd,
	"input.delete.to.line.start":    ActComposerKillLineStart,
	"diff.down":                     "diff.scroll.down",
	"diff.up":                       "diff.scroll.up",
	"diff.page.down":                "diff.scroll.page_down",
	"diff.page.up":                  "diff.scroll.page_up",
	"diff.half_page.down":           "diff.scroll.half_down",
	"diff.half_page.up":             "diff.scroll.half_up",
	"diff.first":                    "diff.scroll.first",
	"diff.last":                     "diff.scroll.last",
	"diff.next_hunk":                "diff.hunk.next",
	"diff.previous_hunk":            "diff.hunk.prev",
	"diff.next_file":                "diff.file.next",
	"diff.previous_file":            "diff.file.prev",
	"diff.toggle_file_tree":         "diff.tree.toggle",
	"diff.single_patch":             "diff.single.toggle",
	"diff.switch_source":            "diff.source.switch",
	"diff.toggle_view":              "diff.view.toggle",
	"diff.toggle_fullscreen":        "diff.fullscreen",
	"diff.mark_reviewed":            "diff.review.mark",
}

var refTable = struct {
	once  sync.Once
	names map[string]bool
}{}

func refSet() map[string]bool {
	refTable.once.Do(func() {
		refTable.names = map[string]bool{}
		for _, n := range parity.ReferenceActions() {
			refTable.names[n] = true
		}
	})
	return refTable.names
}

// ReferenceActions returns the names of the reference TUI's actions, sorted.
func ReferenceActions() []string {
	out := make([]string, 0, len(refSet()))
	for n := range refSet() {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// nativeKnown reports whether a is a built-in or group action. It does not
// consult the reference names, so Registry and Known can use it.
func nativeKnown(a Action) bool {
	if builtinKnown(a) {
		return true
	}
	extReg.mu.RLock()
	defer extReg.mu.RUnlock()
	_, ok := extReg.ids[a]
	return ok
}

// ReferenceAlias returns the Bellu action that the reference name stands for.
// It reports false for a name that is native, unavailable or not a reference
// name, and when the target is not registered.
func ReferenceAlias(name string) (Action, bool) {
	t, ok := refAlias[name]
	if !ok || !refSet()[name] || nativeKnown(Action(name)) || !nativeKnown(t) {
		return "", false
	}
	return t, true
}

// referenceName reports whether a is a name of the reference configuration.
func referenceName(a Action) bool { return refSet()[string(a)] }

// Unavailable reports whether a is a reference action that Bellu Code does not
// provide: a reference name that is neither a Bellu action nor an alias of one.
func Unavailable(a Action) bool {
	if !referenceName(a) || nativeKnown(a) {
		return false
	}
	_, alias := ReferenceAlias(string(a))
	return !alias
}

// UnavailableText is the info toast of an unavailable action (Requirement 21.99).
func UnavailableText(a Action) string { return "Not available in Bellu Code: " + string(a) }

// RegisteredReferenceCount returns the number of reference names the
// configuration accepts: each is a Bellu action, an alias of one, or an
// unavailable action. The parity check fails when it is lower than the number
// of names in reference_actions.json (Requirement 21.100).
func RegisteredReferenceCount() int {
	n := 0
	for name := range refSet() {
		a := Action(name)
		if nativeKnown(a) || Unavailable(a) {
			n++
			continue
		}
		if _, ok := ReferenceAlias(name); ok {
			n++
		}
	}
	return n
}

// UnavailableActions lists the unavailable reference actions, sorted.
func UnavailableActions() []Action {
	var out []Action
	for _, n := range ReferenceActions() {
		if Unavailable(Action(n)) {
			out = append(out, Action(n))
		}
	}
	return out
}

// resolveAliases renames the reference aliases in user to the Bellu actions
// they stand for. A binding written for the Bellu action itself wins over one
// written for its alias.
func resolveAliases(user map[Action][]string) map[Action][]string {
	var out map[Action][]string
	for a, v := range user {
		t, ok := ReferenceAlias(string(a))
		if !ok {
			continue
		}
		if out == nil {
			out = make(map[Action][]string, len(user))
			for k, kv := range user {
				out[k] = kv
			}
		}
		delete(out, a)
		if _, set := user[t]; !set {
			out[t] = v
		}
	}
	if out == nil {
		return user
	}
	return out
}

// unavailableBindings adds a global binding for every unavailable action the
// user bound, so its key answers with the toast. A key that another action
// already holds is reported as a conflict and skipped.
func unavailableBindings(out []Binding, overrides map[Action][]KeySeq, owner map[string]claim, diags *[]Diagnostic) []Binding {
	names := make([]string, 0, len(overrides))
	for a := range overrides {
		if Unavailable(a) {
			names = append(names, string(a))
		}
	}
	sort.Strings(names)
	for _, n := range names {
		a := Action(n)
		var keep []KeySeq
		for _, s := range overrides[a] {
			k := string(CtxGlobal) + "|" + s.String()
			if c, taken := owner[k]; taken {
				*diags = append(*diags, conflictDiag(c.action, a, s.String(), CtxGlobal))
				continue
			}
			owner[k] = claim{binding: len(out), action: a}
			keep = append(keep, s)
		}
		if len(keep) > 0 {
			out = append(out, Binding{Action: a, Ctx: CtxGlobal, Seqs: keep})
		}
	}
	return out
}
