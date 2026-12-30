package session

import (
	"errors"
	"os"
	"runtime"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Dialog kinds the Session_View registers.
const (
	DialogSessionActions store.DialogKind = "session.actions"
	DialogMessageActions store.DialogKind = "session.message"
	DialogRename         store.DialogKind = "session.rename"
	DialogDelete         store.DialogKind = "session.delete"
	DialogRaw            store.DialogKind = "session.raw"
)

// Copy puts text on the clipboard. Tests replace it.
var Copy = func(text string) error {
	_, err := term.Copy(term.ClipboardEnv{Out: os.Stdout, Getenv: os.Getenv, GOOS: runtime.GOOS}, text)
	return err
}

func registerDialogs(reg *app.Registry, v *View) {
	reg.Dialog(DialogSessionActions, v.sessionActionsDialog)
	reg.Dialog(DialogMessageActions, v.messageActionsDialog)
	reg.Dialog(DialogRename, v.renameDialog)
	reg.Dialog(DialogDelete, v.deleteDialog)
	reg.Dialog(DialogRaw, v.rawDialog)
}

func open(kind store.DialogKind, kv ...string) store.DialogOpened {
	args := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		args[kv[i]] = kv[i+1]
	}
	return store.DialogOpened{Dialog: store.DialogState{Kind: kind, Args: args}}
}

func (v *View) sessionActionsDialog(env app.Env, d store.DialogState) *app.DialogEntry {
	id := d.Args["session_id"]
	items := []dialogs.Item{
		{ID: "new", Title: "New session", Hint: env.Keys.Display(keys.ActSessionNew)},
		{ID: "rename", Title: "Rename session"},
		{ID: "delete", Title: "Delete session"},
		{ID: "fork", Title: "Fork session"},
		{ID: "undo", Title: "Undo last message", Hint: env.Keys.Display(keys.ActUndo)},
		{ID: "redo", Title: "Redo", Hint: env.Keys.Display(keys.ActRedo)},
		{ID: "compact", Title: "Compact session", Hint: env.Keys.Display(keys.ActCompact)},
		{ID: "export", Title: "Export session", Hint: env.Keys.Display(keys.ActExport)},
	}
	return &app.DialogEntry{
		Dialog: dialogs.NewSelect("Session actions", items),
		Done: func(env app.Env, r dialogs.Result) app.Outcome {
			if !r.Accepted {
				return app.Outcome{}
			}
			switch r.Value {
			case "rename":
				return app.Outcome{Msgs: []any{open(DialogRename, "session_id", id, "title", titleOf(env.State, id))}}
			case "delete":
				return app.Outcome{Msgs: []any{open(DialogDelete, "session_id", id)}}
			case "fork":
				return app.Outcome{Effects: eff(app.EffSessionFork, "session_id", id)}
			}
			act := map[any]keys.Action{"new": keys.ActSessionNew, "undo": keys.ActUndo, "redo": keys.ActRedo,
				"compact": keys.ActCompact, "export": keys.ActExport}[r.Value]
			if act == "" {
				return app.Outcome{}
			}
			return v.sessionAction(env, id, act)
		},
	}
}

func titleOf(st store.State, id string) string {
	if ss := st.Sessions[id]; ss != nil && ss.Meta.Title != "" {
		return ss.Meta.Title
	}
	for _, x := range st.SessionList {
		if x.ID == id {
			return x.Title
		}
	}
	return ""
}

// renameDialog asks for a title of 1 to 200 characters (Requirements 9.5, 9.6).
// A rejected title keeps the dialog open with the typed text.
func (v *View) renameDialog(env app.Env, d store.DialogState) *app.DialogEntry {
	id := d.Args["session_id"]
	p := dialogs.NewPrompt("Rename session", d.Args["title"])
	p.Validate = func(s string) error {
		_, err := store.ValidateTitle(s)
		switch {
		case errors.Is(err, store.ErrTitleEmpty):
			//lint:ignore ST1005 user-facing sentence shown verbatim in the dialog
			return errors.New("The title is empty. Type 1 to 200 characters.")
		case errors.Is(err, store.ErrTitleTooLong):
			//lint:ignore ST1005 user-facing sentence shown verbatim in the dialog
			return errors.New("The title is longer than 200 characters.")
		}
		return err
	}
	return &app.DialogEntry{Dialog: p, Done: func(env app.Env, r dialogs.Result) app.Outcome {
		if !r.Accepted {
			return app.Outcome{}
		}
		title, _ := store.ValidateTitle(r.Value.(string))
		v.sess(id).rename = title
		return app.Outcome{Effects: eff(app.EffSessionRename, "session_id", id, "title", title)}
	}}
}

// deleteDialog confirms a delete and names the session title (Requirement 9.7).
func (v *View) deleteDialog(env app.Env, d store.DialogState) *app.DialogEntry {
	id := d.Args["session_id"]
	title := strings.TrimSpace(titleOf(env.State, id))
	if title == "" {
		title = id
	}
	return &app.DialogEntry{
		Dialog: dialogs.NewConfirm("Delete session", "Delete \""+title+"\"? This cannot be undone."),
		Done: func(env app.Env, r dialogs.Result) app.Outcome {
			if !r.Accepted {
				return app.Outcome{}
			}
			return app.Outcome{Effects: eff(app.EffSessionDelete, "session_id", id)}
		},
	}
}

// messageActionsDialog offers copy, revert, fork and raw content for one message.
func (v *View) messageActionsDialog(env app.Env, d store.DialogState) *app.DialogEntry {
	id, mid := d.Args["session_id"], d.Args["message_id"]
	items := []dialogs.Item{
		{ID: "copy", Title: "Copy message"},
		{ID: "revert", Title: "Revert to this message"},
		{ID: "fork", Title: "Fork from this message"},
		{ID: "raw", Title: "View raw content"},
	}
	if _, ok := messageShell(sessionMessage(env.State.Sessions[id], mid)); ok {
		items = append(items, dialogs.Item{ID: shellDialogItem, Title: "View shell output"})
	}
	return &app.DialogEntry{
		Dialog: dialogs.NewSelect("Message actions", items),
		Done: func(env app.Env, r dialogs.Result) app.Outcome {
			if !r.Accepted {
				return app.Outcome{}
			}
			ss := env.State.Sessions[id]
			var m *store.MessageState
			if ss != nil {
				m = ss.Messages[mid]
			}
			if m == nil {
				return app.Outcome{Msgs: []any{toast(store.ToastError, "That message is no longer available.", env)}}
			}
			switch r.Value {
			case "copy":
				if err := Copy(messageText(m)); err != nil {
					return app.Outcome{Msgs: []any{toast(store.ToastError, store.ErrorToastText("Could not copy: "+err.Error()), env)}}
				}
				return app.Outcome{Msgs: []any{toast(store.ToastSuccess, "Copied", env)}}
			case "revert":
				return v.revert(env, id, v.sess(id), m)
			case "fork":
				return app.Outcome{Effects: eff(app.EffSessionFork, "session_id", id, "message_id", mid)}
			case "raw":
				return app.Outcome{Msgs: []any{open(DialogRaw, "session_id", id, "message_id", mid)}}
			case shellDialogItem:
				if d, ok := messageShell(m); ok {
					return openDialog(d)
				}
			}
			return app.Outcome{}
		},
	}
}

// rawDialog shows the raw content of the message the action ran on.
func (v *View) rawDialog(env app.Env, d store.DialogState) *app.DialogEntry {
	ss := env.State.Sessions[d.Args["session_id"]]
	if ss == nil || ss.Messages[d.Args["message_id"]] == nil {
		return nil
	}
	m := ss.Messages[d.Args["message_id"]]
	var sb strings.Builder
	sb.WriteString(m.Meta.Role + " " + m.Meta.ID)
	for _, p := range m.Parts {
		sb.WriteString("\n[" + p.Part.Type + "] ")
		if len(p.Part.Raw) > 0 {
			sb.Write(p.Part.Raw)
		} else {
			sb.Write(p.Part.Data)
		}
	}
	return &app.DialogEntry{Dialog: dialogs.NewAlert("Raw content", sb.String())}
}
