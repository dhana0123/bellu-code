package app

import (
	"context"
	"sync/atomic"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// ActIntelConnect connects the Core to Bellu Intel, the hosted security
// knowledge graph, through the device sign-in of the provider dialog: a URL
// and a code to enter in the browser. When the Core is connected already it
// says so.
const ActIntelConnect = keys.ActIntelConnect

// intelEffects is the DialogEffects of the running program, set by
// RegisterProviderDialogs. Handlers are registered once per process, so the
// handler of ActIntelConnect reads it here.
var intelEffects atomic.Pointer[DialogEffects]

func init() {
	RegisterHandlers(map[keys.Action]Handler{
		ActIntelConnect: func(_ *Model, _ Env, _ keys.Action) Outcome {
			e := intelEffects.Load()
			if e == nil {
				return Outcome{}
			}
			return e.connectIntel()
		},
		keys.ActIntelOwnGraph: func(_ *Model, _ Env, _ keys.Action) Outcome {
			return Outcome{Msgs: []any{OpenSettingsPage{ID: "knowledge-graph"}}}
		},
	})
}

// IntelConnected reports a finished sign-in, so the views read the setup and
// the vulnerability source again.
type IntelConnected struct{}

// OpenSettingsPage opens the Settings page on the settings page with this id
// ("knowledge-graph" for the own graph setup).
type OpenSettingsPage struct{ ID string }

// intelStatusAPI is the part of the Core client that reads the connection.
type intelStatusAPI interface {
	IntelStatus(context.Context) (api.IntelStatus, error)
}

// connectIntel runs ActIntelConnect.
func (e *DialogEffects) connectIntel() Outcome {
	if s, ok := e.API.(intelStatusAPI); ok {
		ctx, cancel := callCtx()
		st, err := s.IntelStatus(ctx)
		cancel()
		if err == nil && st.Connected {
			who := st.Email
			if who == "" {
				who = st.Name
			}
			text := "Bellu Intel is connected"
			if who != "" {
				text += " as " + who
			}
			return Outcome{Msgs: []any{e.toast(store.ToastSuccess, text+".")}}
		}
	}
	return e.startLogin()
}
