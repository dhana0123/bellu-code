package prefs

// Composer preferences (Requirement 21.58 and 21.59). Task 22.9 adds the
// settings toggles for them in ext_screens.go.
func init() {
	RegisterExt(Key{
		Name:    "paste_summary",
		Env:     "BELLU_TUI_PASTE_SUMMARY",
		Kind:    KindBool,
		Default: true,
		Doc:     "Collapse pasted text over five lines into a paste chip; off inserts it verbatim.",
	})
	RegisterExt(Key{
		Name:    "file_context",
		Env:     "BELLU_TUI_FILE_CONTEXT",
		Kind:    KindBool,
		Default: true,
		Doc:     "Send @ file references as file parts with chips; off sends them as plain path text.",
	})
}
