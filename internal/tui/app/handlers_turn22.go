package app

import (
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// The Turn_Footer actions of task 23.2 change a preference, save it and let the
// Timeline redraw from the new value (Requirements 22.23 and 22.25).
func init() {
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActCycleTurnSummary: cycleTurnSummary,
		keys.ActToggleTPS:        toggleTPS,
	})
}

// setExtPref stores one extension preference in the state and returns the
// effect that saves it.
func (m *Model) setExtPref(key string, v any, saved string) store.Effect {
	ext := make(map[string]any, len(m.st.Prefs.Ext)+1)
	for k, o := range m.st.Prefs.Ext {
		ext[k] = o
	}
	ext[key] = v
	m.st.Prefs.Ext = ext
	return store.NewEffect(store.EffSavePrefs, "key", key, "value", saved)
}

func cycleTurnSummary(m *Model, env Env, _ keys.Action) Outcome {
	next := prefs.NextTurnSummary(m.st.Prefs.TurnSummary())
	eff := m.setExtPref(prefs.KeyTurnSummary, next, next)
	return Outcome{
		Effects: []store.Effect{eff},
		Msgs:    []any{store.ToastShown{Level: store.ToastInfo, Text: "Turn summary: " + next, At: env.Now.UnixMilli()}},
	}
}

func toggleTPS(m *Model, env Env, _ keys.Action) Outcome {
	on := !m.st.Prefs.ShowTPS()
	val, text := "false", "Tokens per second: off"
	if on {
		val, text = "true", "Tokens per second: on"
	}
	eff := m.setExtPref(prefs.KeyTPS, on, val)
	return Outcome{
		Effects: []store.Effect{eff},
		Msgs:    []any{store.ToastShown{Level: store.ToastInfo, Text: text, At: env.Now.UnixMilli()}},
	}
}
