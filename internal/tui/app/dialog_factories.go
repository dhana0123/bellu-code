package app

import (
	"encoding/json"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// DialogMessageActions is the kind of the message action dialog. The
// Session_View opens it with the session_id and message_id arguments.
const DialogMessageActions = dialogs.KindMessageActions

// CoreDialogs configures RegisterCoreDialogs.
type CoreDialogs struct {
	// CustomThemes returns the names of the custom themes that loaded; nil
	// lists none.
	CustomThemes func() []string
	// ThemeFailures returns the custom themes that failed to load; nil lists
	// none (Requirement 21.105).
	ThemeFailures func() []theme.LoadFailure
}

// RegisterCoreDialogs registers the factories of the command palette, help,
// session list, model, agent, theme and status dialogs, of the rename, delete
// confirmation and raw message views they open, and of the message action
// dialog.
func RegisterCoreDialogs(reg *Registry, opt CoreDialogs) {
	reg.Dialog(DialogPalette, func(env Env, _ store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewPalette(env.Keys), Done: func(_ Env, r dialogs.Result) Outcome {
			if a, ok := r.Value.(keys.Action); ok && r.Accepted {
				if _, isSetting := keys.SettingID(a); isSetting {
					// The Settings_Dialog does not exist yet; open the Settings page.
					return Outcome{Msgs: []any{RunAction{Action: keys.ActGoSettings}}}
				}
				return Outcome{Msgs: []any{RunAction{Action: a}}}
			}
			return Outcome{}
		}}
	})
	reg.Dialog(DialogHelp, func(env Env, _ store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewHelp(env.Keys)}
	})
	reg.Dialog(DialogMigrationNote, func(env Env, _ store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewMigrationNote(env.Keys)}
	})
	reg.Dialog(DialogSessions, func(env Env, _ store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewSessionList(env.State, env.Now), Done: func(_ Env, r dialogs.Result) Outcome {
			if p, ok := r.Value.(dialogs.SessionPick); ok && r.Accepted {
				return Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: p.ID}}}}
			}
			return Outcome{}
		}}
	})
	reg.Dialog(DialogModels, func(env Env, _ store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewModelDialog(env.State), Done: func(_ Env, r dialogs.Result) Outcome {
			if c, ok := r.Value.(dialogs.ModelChoice); ok && r.Accepted {
				return Outcome{Msgs: []any{ModelChosen{Choice: c}}}
			}
			return Outcome{}
		}}
	})
	reg.Dialog(DialogAgents, func(env Env, _ store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewAgentDialog(env.State), Done: func(_ Env, r dialogs.Result) Outcome {
			if c, ok := r.Value.(dialogs.AgentChoice); ok && r.Accepted {
				return Outcome{Msgs: []any{AgentChosen{Name: c.Name}}}
			}
			return Outcome{}
		}}
	})
	reg.Dialog(DialogThemes, func(env Env, _ store.DialogState) *DialogEntry {
		var custom []string
		if opt.CustomThemes != nil {
			custom = opt.CustomThemes()
		}
		var failed []theme.LoadFailure
		if opt.ThemeFailures != nil {
			failed = opt.ThemeFailures()
		}
		return &DialogEntry{Dialog: dialogs.NewThemeDialog(env.State, custom, failed...), Done: func(_ Env, r dialogs.Result) Outcome {
			if p, ok := r.Value.(dialogs.ThemePick); ok && r.Accepted {
				return Outcome{Msgs: []any{ThemeChosen{Pick: p}}}
			}
			return Outcome{}
		}}
	})
	reg.Dialog(DialogStatus, func(Env, store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewStatusDialog()}
	})
	reg.Dialog(dialogs.KindRename, func(_ Env, d store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewRename(d.Args["session_id"], d.Args["title"])}
	})
	reg.Dialog(dialogs.KindConfirm, func(_ Env, d store.DialogState) *DialogEntry {
		if d.Args["op"] != dialogs.ConfirmDeleteSession {
			return nil
		}
		id := d.Args["session_id"]
		return &DialogEntry{Dialog: dialogs.NewDeleteConfirm(d.Args["title"]), Done: func(_ Env, r dialogs.Result) Outcome {
			if !r.Accepted {
				return Outcome{}
			}
			return Outcome{Effects: []store.Effect{store.NewEffect(EffSessionDelete, "session_id", id)}}
		}}
	})
	reg.Dialog(dialogs.KindRaw, func(_ Env, d store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewViewer("Raw message", d.Args["text"])}
	})
	reg.Dialog(DialogMessageActions, func(_ Env, d store.DialogState) *DialogEntry {
		return &DialogEntry{Dialog: dialogs.NewMessageActions(d.Args["session_id"], d.Args["message_id"]), Done: messageActionDone}
	})
}

// messageActionDone runs the chosen action on the message the dialog was
// opened for, and on no other.
func messageActionDone(env Env, r dialogs.Result) Outcome {
	a, ok := r.Value.(dialogs.MessageAction)
	if !ok || !r.Accepted {
		return Outcome{}
	}
	args := []string{"session_id", a.SessionID, "message_id", a.MessageID}
	switch a.Action {
	case dialogs.MsgCopy:
		text := ""
		if ms := messageOf(env.State, a.SessionID, a.MessageID); ms != nil {
			text = MessageText(ms)
		}
		return Outcome{Effects: []store.Effect{store.NewEffect(dialogs.EffCopyText, "text", text)}}
	case dialogs.MsgRevert:
		return Outcome{Effects: []store.Effect{store.NewEffect(EffSessionRevert, args...)}}
	case dialogs.MsgFork:
		return Outcome{Effects: []store.Effect{store.NewEffect(EffSessionFork, args...)}}
	case dialogs.MsgRaw:
		text := ""
		if ms := messageOf(env.State, a.SessionID, a.MessageID); ms != nil {
			text = RawMessage(ms)
		}
		return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindRaw, Args: map[string]string{"text": text}}}}}
	}
	return Outcome{}
}

func messageOf(st store.State, sessionID, messageID string) *store.MessageState {
	if ss := st.Sessions[sessionID]; ss != nil {
		return ss.Messages[messageID]
	}
	return nil
}

// MessageText joins the text parts of a message, separated by a blank line.
func MessageText(ms *store.MessageState) string {
	var out []string
	for _, p := range ms.Parts {
		if p.Part.Type == "text" {
			if t := p.Part.Text(); t != "" {
				out = append(out, t)
			}
		}
	}
	return strings.Join(out, "\n\n")
}

// RawMessage is the message record and the parts as the Core sent them, as
// indented JSON, for the raw content view.
func RawMessage(ms *store.MessageState) string {
	parts := make([]json.RawMessage, 0, len(ms.Parts))
	for _, p := range ms.Parts {
		if len(p.Part.Raw) > 0 {
			parts = append(parts, p.Part.Raw)
			continue
		}
		if b, err := json.Marshal(p.Part); err == nil {
			parts = append(parts, b)
		}
	}
	b, err := json.MarshalIndent(map[string]any{"message": ms.Meta, "parts": parts}, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(b)
}
