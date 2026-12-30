package app

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Handlers of the view preferences of task 23.6 (Requirements 22.1 to 22.6):
// `tui.submit_scroll`, `tui.scrollbar` and `tui.verbosity`. Each handler writes
// the value into the in-memory preferences, so the Timeline redraws from it at
// once, and saves it with the preference mechanism of 21.124. The scroll itself
// (to the newest row on send, `bottom`) is done by the Session_View, which owns
// the scroll position.
func init() {
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActSubmitScrollToggle: toggleSubmitScroll,
		keys.ActToggleScrollbar:    toggleScrollbar,
		keys.ActVerbosityCycle:     cycleVerbosity,
	})
	RegisterMsgHandler("view22_titles", -1000, func(m *Model, _ Env, _ any) (Outcome, bool) {
		SyncViewTitles(m.st.Prefs)
		return Outcome{}, false
	})
}

// SubmitScrollLabel is the label of a `tui.submit_scroll` value in the Settings
// page and the Command_Palette (Requirement 22.1).
func SubmitScrollLabel(v string) string {
	if v == prefs.SubmitScrollKeep {
		return "keep position"
	}
	return "jump to latest"
}

// SyncViewTitles sets the palette titles of the view actions from the current
// preferences: `Verbosity: Low`, `Show session scrollbar` or `Hide session
// scrollbar`, and `Scroll on send: jump to latest`.
func SyncViewTitles(p prefs.Prefs) {
	level := strings.ToLower(p.String(prefs.KeyVerbosity))
	if level == "" {
		level = prefs.VerbosityMedium
	}
	keys.SetTitle(keys.ActVerbosityCycle, "Verbosity: "+strings.ToUpper(level[:1])+level[1:])
	if p.Bool(prefs.KeyScrollbar) {
		keys.SetTitle(keys.ActToggleScrollbar, "Hide session scrollbar")
	} else {
		keys.SetTitle(keys.ActToggleScrollbar, "Show session scrollbar")
	}
	keys.SetTitle(keys.ActSubmitScrollToggle, "Scroll on send: "+SubmitScrollLabel(p.String(prefs.KeySubmitScroll)))
}

// setExt writes one extension preference and saves it.
func (m *Model) setExt(key string, v any, saved string) Outcome {
	ext := make(map[string]any, len(m.st.Prefs.Ext)+1)
	for k, x := range m.st.Prefs.Ext {
		ext[k] = x
	}
	ext[key] = v
	m.st.Prefs.Ext = ext
	SyncViewTitles(m.st.Prefs)
	return Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", key, "value", saved)}}
}

func toggleSubmitScroll(m *Model, env Env, _ keys.Action) Outcome {
	next := prefs.SubmitScrollKeep
	if m.st.Prefs.String(prefs.KeySubmitScroll) == prefs.SubmitScrollKeep {
		next = prefs.SubmitScrollBottom
	}
	out := m.setExt(prefs.KeySubmitScroll, next, next)
	out.Msgs = append(out.Msgs, store.ToastShown{Level: store.ToastInfo, Text: "Scroll on send: " + SubmitScrollLabel(next), At: env.Now.UnixMilli()})
	return out
}

func toggleScrollbar(m *Model, _ Env, _ keys.Action) Outcome {
	on := !m.st.Prefs.Bool(prefs.KeyScrollbar)
	saved := "false"
	if on {
		saved = "true"
	}
	return m.setExt(prefs.KeyScrollbar, on, saved)
}

func cycleVerbosity(m *Model, env Env, _ keys.Action) Outcome {
	next := prefs.VerbosityLow
	switch strings.ToLower(m.st.Prefs.String(prefs.KeyVerbosity)) {
	case prefs.VerbosityLow:
		next = prefs.VerbosityMedium
	case prefs.VerbosityMedium, "":
		next = prefs.VerbosityHigh
	}
	out := m.setExt(prefs.KeyVerbosity, next, next)
	out.Msgs = append(out.Msgs, store.ToastShown{Level: store.ToastInfo, Text: "Verbosity: " + next, At: env.Now.UnixMilli()})
	return out
}

// RouteOrigin returns the screen cell of the top-left cell of the route area,
// below the body strips and the Session_Tab strip, for regions that read raw
// mouse messages (the Scrollbar drag).
func (m *Model) RouteOrigin() (x, y int) { return m.routeOrigin(m.layout()) }

// MouseWanted reports whether mouse events reach the views: the mouse
// preference is on, the terminal is large enough and no Dialog is open.
func (m *Model) MouseWanted() bool { return m.mouseEnabled() && len(m.live) == 0 }

// Prefs returns the current preferences.
func (m *Model) Prefs() prefs.Prefs { return m.st.Prefs }
