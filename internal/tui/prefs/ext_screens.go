package prefs

// Display preferences of Requirements 21.122 and 21.123. The composer keys
// `paste_summary` and `file_context` are registered in ext_composer.go; the
// toggle actions of task 22.9 write all four.
func init() {
	RegisterExt(Key{
		Name:    "animations",
		Env:     "BELLU_TUI_ANIMATIONS",
		Kind:    KindBool,
		Default: true,
		Doc:     "Animate spinners and reveal streamed text smoothly; off draws one static glyph.",
	})
	RegisterExt(Key{
		Name:    "diff_wrap",
		Env:     "BELLU_TUI_DIFF_WRAP",
		Kind:    KindBool,
		Default: true,
		Doc:     "Wrap long diff lines; off keeps them on one line and scrolls the diff sideways.",
	})
}
