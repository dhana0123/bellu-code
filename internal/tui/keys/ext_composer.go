package keys

// Composer actions added by task 22.5 (Requirements 21.41 to 21.44).
const (
	// ActComposerClear removes all Composer text and chips. The removed text
	// stays in the undo ring.
	ActComposerClear Action = "composer.clear"
	// ActComposerQueue submits the prompt with delivery `queue`.
	ActComposerQueue Action = "composer.queue"
	// ActComposerPaste pastes the clipboard text, or attaches a clipboard image.
	ActComposerPaste Action = "composer.paste"
)

// ctrl+c is the interrupt signal and ctrl+u is half-page-up, so the clear key
// is ctrl+l. The paste key has alt+v for terminals that keep ctrl+v for
// themselves.
func init() {
	RegisterGroup("composer", []ExtAction{
		{ID: ActComposerClear, Title: "Composer: clear input", Key: "ctrl+l"},
		{ID: ActComposerQueue, Title: "Composer: queue prompt", Key: "<leader>return"},
		{ID: ActComposerPaste, Title: "Composer: paste from clipboard", Key: "ctrl+v", Fallbacks: []string{"alt+v"}},
	})
}
