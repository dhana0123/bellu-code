package keys

// Actions added for the reference chords of the spec tui-reference-consistency
// (Requirement 1.5, 1.10, 1.12, 1.13). Composer actions apply in the contexts
// where the Composer holds text input.
const (
	ActCopyLastAssistant Action = "session.copy_last_assistant"
	ActSessionRename     Action = "session.rename"

	ActComposerUndo                 Action = "composer.undo"
	ActComposerMoveLeft             Action = "composer.move_left"
	ActComposerMoveRight            Action = "composer.move_right"
	ActComposerLineHome             Action = "composer.line_home"
	ActComposerLineEnd              Action = "composer.line_end"
	ActComposerVisualLineHome       Action = "composer.visual_line_home"
	ActComposerVisualLineEnd        Action = "composer.visual_line_end"
	ActComposerSelectVisualLineHome Action = "composer.select_visual_line_home"
	ActComposerSelectVisualLineEnd  Action = "composer.select_visual_line_end"
	ActComposerSelectBufferStart    Action = "composer.select_buffer_start"
	ActComposerSelectBufferEnd      Action = "composer.select_buffer_end"
	ActComposerSelectUp             Action = "composer.select_up"
	ActComposerSelectDown           Action = "composer.select_down"
	ActComposerDeleteLine           Action = "composer.delete_line"
	ActComposerDeleteLineEnd        Action = "composer.delete_to_line_end"
	ActComposerDeleteChar           Action = "composer.delete_char"
	ActComposerDeleteWordBack       Action = "composer.delete_word_backward"
	ActComposerWordForward          Action = "composer.word_forward"
	ActComposerWordBack             Action = "composer.word_backward"
	ActAutocompleteComplete         Action = "composer.autocomplete_complete"
	ActAutocompletePrev             Action = "composer.autocomplete_prev"
	ActAutocompleteNext             Action = "composer.autocomplete_next"
)

func init() {
	c := func(id Action, title string, keys ...string) ExtAction {
		return ExtAction{ID: id, Title: title, Ctxs: composerCtxs, Keys: keys}
	}
	RegisterGroup("ref23", []ExtAction{
		{ID: ActCopyLastAssistant, Title: "Copy last assistant message", Ctx: CtxSession, Key: "<leader>y"},
		{ID: ActSessionRename, Title: "Rename session", Ctx: CtxSession, Key: "ctrl+r"},
		c(ActComposerUndo, "Undo prompt edit", "ctrl+-", "super+z"),
		c(ActComposerMoveLeft, "Composer: move left", "ctrl+b"),
		// ctrl+f is the permission prompt fullscreen chord in the Session_View;
		// there the root falls back to move right when no prompt is shown.
		{ID: ActComposerMoveRight, Title: "Composer: move right", Ctx: CtxHome, Key: "ctrl+f"},
		c(ActComposerLineHome, "Composer: go to line start", "ctrl+a"),
		c(ActComposerLineEnd, "Composer: go to line end", "ctrl+e"),
		c(ActComposerVisualLineHome, "Composer: go to visual line start", "alt+a"),
		c(ActComposerVisualLineEnd, "Composer: go to visual line end", "alt+e"),
		c(ActComposerSelectVisualLineHome, "Composer: select to visual line start", "alt+shift+a"),
		c(ActComposerSelectVisualLineEnd, "Composer: select to visual line end", "alt+shift+e"),
		c(ActComposerSelectBufferStart, "Composer: select to buffer start", "shift+home"),
		c(ActComposerSelectBufferEnd, "Composer: select to buffer end", "shift+end"),
		c(ActComposerSelectUp, "Composer: select up", "shift+up"),
		c(ActComposerSelectDown, "Composer: select down", "shift+down"),
		c(ActComposerDeleteLine, "Composer: delete line", "ctrl+shift+d"),
		c(ActComposerDeleteLineEnd, "Composer: delete to line end", "ctrl+k"),
		// ctrl+d exits when the Composer is empty (see ActExit).
		c(ActComposerDeleteChar, "Composer: delete character", "ctrl+d", "delete", "shift+delete"),
		c(ActComposerDeleteWordBack, "Composer: delete word backward", "ctrl+w", "ctrl+backspace", "alt+backspace"),
		c(ActComposerWordForward, "Composer: move word forward", "alt+f", "alt+right", "ctrl+right"),
		c(ActComposerWordBack, "Composer: move word backward", "alt+b", "alt+left", "ctrl+left"),
		// ctrl+p opens the Command_Palette when no suggestions are shown.
		c(ActAutocompleteComplete, "Composer: complete the suggestion", "tab"),
		c(ActAutocompletePrev, "Composer: previous suggestion", "ctrl+p"),
		c(ActAutocompleteNext, "Composer: next suggestion", "ctrl+n"),
	})
}
