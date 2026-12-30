package app

import (
	"context"
	"errors"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// Terminal panel extensions (Requirements 21.21 to 21.29): the Terminal_Tabs
// stay connected while the panel is hidden, so the results of the terminal
// effects go to a panels.TermHub whether or not the panel is open; the
// full-screen panel draws over the whole body; the panel actions run from the
// palette; and a shell command is stopped with POST /api/shell/{id}/kill.

var termHubs sync.Map // *Registry -> *panels.TermHub

func hubOf(r *Registry) *panels.TermHub {
	if h, ok := termHubs.Load(r); ok {
		return h.(*panels.TermHub)
	}
	return nil
}

func init() {
	RegisterMsgHandler("terminal-hub", 10, terminalMessage)
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActTerminalToggle:     terminalAction,
		keys.ActTerminalHide:       terminalAction,
		keys.ActTerminalFullscreen: terminalAction,
		keys.ActTerminalSelect:     terminalAction,
		keys.ActTerminalNew:        terminalAction,
		keys.ActTerminalTabs:       terminalAction,
	})
	AddOverlay("terminal-full", 90, terminalFullOverlay)
}

// terminalMessage tells the hub the area the full-screen panel fills and
// applies the terminal effect results, which the hub routes to the tab they
// belong to.
func terminalMessage(m *Model, env Env, msg any) (Outcome, bool) {
	h := hubOf(m.reg)
	if h == nil {
		return Outcome{}, false
	}
	h.SetArea(env.State.Size.Width, max(env.State.Size.Height-1, 0))
	if ev, ok := msg.(panels.TermEvent); ok {
		return Outcome{Effects: h.Event(ev)}, true
	}
	return Outcome{}, false
}

func terminalOpen(env Env) bool {
	n := len(env.State.Dialogs)
	return n > 0 && env.State.Dialogs[n-1].Kind == panels.KindTerminal
}

var openTerminal = store.DialogOpened{Dialog: store.DialogState{Kind: panels.KindTerminal}}

// terminalAction runs the terminal panel actions from outside the panel (the
// palette, the session shortcut). Inside the panel the dialog handles its own
// keys.
func terminalAction(m *Model, env Env, a keys.Action) Outcome {
	open := terminalOpen(env)
	if a == keys.ActTerminalHide {
		if open { // hiding keeps the shells connected, as the toggle does
			return Outcome{Msgs: []any{store.DialogClosed{}}}
		}
		return Outcome{} // nothing is shown to hide
	}
	if a == keys.ActTerminalToggle && open {
		return Outcome{Msgs: []any{store.DialogClosed{}}}
	}
	h := hubOf(m.reg)
	if h == nil || env.State.Route.Kind != store.RouteSession {
		if open {
			return Outcome{}
		}
		return Outcome{Msgs: []any{openTerminal}} // the factory says a session is needed
	}
	sid := env.State.Route.SessionID
	var out Outcome
	switch a {
	case keys.ActTerminalFullscreen:
		h.ToggleFullscreen(sid)
	case keys.ActTerminalTabs:
		h.FocusTabs(sid)
	case keys.ActTerminalNew:
		// Without a tab yet, opening the panel starts the first one.
		if fx, ok := h.NewTab(sid); ok {
			out.Effects = fx
		}
	}
	if !open {
		out.Msgs = append(out.Msgs, openTerminal)
	}
	if a == keys.ActTerminalSelect {
		out.Msgs = append(out.Msgs, store.DialogOpened{Dialog: panels.SelectDialogState(sid)})
	}
	return out
}

// terminalFullOverlay draws the full-screen terminal panel over the body, then
// the toasts again so an error stays visible.
func terminalFullOverlay(env Env, lay Layout, rows []string) {
	frame := panels.TakeFullFrame()
	if frame == nil {
		return
	}
	for i := range rows {
		line := ""
		if i < len(frame) {
			line = frame[i]
		}
		rows[i] = padTo(line, lay.Body.W)
	}
	overlayToasts(rows, lay, env.State.Toasts)
}

// shellKiller is the part of the Core client that stops a shell command.
type shellKiller interface {
	ShellKill(ctx context.Context, id string) error
}

// shellKill runs EffShellKill. The Core message of a rejection goes to an
// error toast and to the panel, which keeps the shell listed.
func (e *PanelEffects) shellKill(ctx context.Context, eff store.Effect) []any {
	id := eff.Args["shell_id"]
	k, ok := e.API.(shellKiller)
	var err error
	if !ok {
		err = errors.New("stopping shell commands is not available in this build")
	} else {
		cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
		defer cancel()
		err = k.ShellKill(cctx, id)
	}
	if err == nil {
		return []any{panels.ShellKillResult{ShellID: id}}
	}
	if ctx.Err() != nil {
		return nil
	}
	text := dialogs.Redact(err.Error())
	return []any{
		panels.ShellKillResult{ShellID: id, Err: text},
		dialogs.ToastReq{Level: store.ToastError, Text: text},
	}
}
