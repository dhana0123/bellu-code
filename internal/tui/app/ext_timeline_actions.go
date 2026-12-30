package app

import (
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// The Timeline actions of task 22.7 that move the Timeline are run by the
// Session_View. The markdown source toggle is a preference, so the root runs
// it: it flips `tui.markdown_source`, saves it and the Timeline redraws from
// the new value (Requirement 21.85).
func init() {
	ViewActions = append(ViewActions, keys.ActJumpLastUser, keys.ActGoToError, keys.ActGoToRequest,
		keys.ActBackToParent, keys.ActShellOutput)
	RegisterHandlers(map[keys.Action]Handler{keys.ActToggleMarkdownSource: toggleMarkdownSource})
}

func toggleMarkdownSource(m *Model, env Env, _ keys.Action) Outcome {
	on := !m.st.Prefs.Bool(prefs.KeyMarkdownSource)
	ext := make(map[string]any, len(m.st.Prefs.Ext)+1)
	for k, v := range m.st.Prefs.Ext {
		ext[k] = v
	}
	ext[prefs.KeyMarkdownSource] = on
	m.st.Prefs.Ext = ext
	val, text := "false", "Markdown source: off"
	if on {
		val, text = "true", "Markdown source: on"
	}
	return Outcome{
		Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", prefs.KeyMarkdownSource, "value", val)},
		Msgs:    []any{store.ToastShown{Level: store.ToastInfo, Text: text, At: env.Now.UnixMilli()}},
	}
}
