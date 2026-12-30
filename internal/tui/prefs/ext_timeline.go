package prefs

// KeyMarkdownSource shows message and reasoning text as the Core returned it,
// with no markdown rendering (Requirements 21.85, 21.86).
const KeyMarkdownSource = "tui.markdown_source"

func init() {
	RegisterExt(Key{
		Name: KeyMarkdownSource, Env: "BELLU_TUI_MARKDOWN_SOURCE", Kind: KindBool, Default: false,
		Doc: "Show user and assistant messages and reasoning as plain source text, without markdown rendering.",
	})
}
