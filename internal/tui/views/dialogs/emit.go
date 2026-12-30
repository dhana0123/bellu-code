package dialogs

import (
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Effect kinds the core dialogs ask the app to run. Args per kind are listed
// beside each. The app registers a handler for each in Runner.Custom.
const (
	EffLoadModels      store.EffectKind = "dlg_load_models"       // (none)
	EffToggleFavorite  store.EffectKind = "dlg_toggle_favorite"   // provider_id, model_id, on
	EffLoadAgents      store.EffectKind = "dlg_load_agents"       // (none)
	EffLoadSessionList store.EffectKind = "dlg_load_session_list" // (none)
	EffLoadStatus      store.EffectKind = "dlg_load_status"       // (none)
	EffCopyText        store.EffectKind = "dlg_copy_text"         // text
)

// Kinds of the Session_View effects that the dialogs also start. The values
// equal app.EffSessionRename and the like; a test in package app checks it.
const (
	EffSessionRename store.EffectKind = "session_rename" // session_id, title
	EffSessionDelete store.EffectKind = "session_delete" // session_id
	EffSessionFork   store.EffectKind = "session_fork"   // session_id, message_id
	EffSessionRevert store.EffectKind = "session_revert" // session_id, message_id
)

// Dialog kinds the core dialogs open on top of each other, and that other
// parts of the UI (the Session_View) open directly.
const (
	KindRename         store.DialogKind = "rename"          // args: session_id, title
	KindConfirm        store.DialogKind = "confirm"         // args: op, session_id, title
	KindMessageActions store.DialogKind = "message_actions" // args: session_id, message_id
	KindRaw            store.DialogKind = "raw"             // args: text
	KindProvider       store.DialogKind = "provider"        // equals app.DialogProvider
)

// ConfirmDeleteSession is the "op" argument of a KindConfirm dialog that
// deletes a session.
const ConfirmDeleteSession = "delete_session"

// Emission is what a dialog asks the app to do besides closing. The app drains
// it after every key, mouse event and message the dialog handles.
type Emission struct {
	Msgs    []any
	Effects []store.Effect
}

// Emitter is implemented by dialogs that emit messages and effects.
type Emitter interface {
	// Drain returns and clears what the dialog emitted since the last call.
	Drain() Emission
}

// Updater is implemented by dialogs that receive the results of effects.
// The result may close the dialog.
type Updater interface {
	Update(msg any) Result
}

// DialogMsg marks the messages the core dialogs and their effect handlers
// exchange. The app routes them to the open dialogs.
type DialogMsg interface{ dialogMsg() }

type dlgMsg struct{}

func (dlgMsg) dialogMsg() {}

// Msg is embedded by message types defined outside this package (the panels)
// so that the app routes them to the open dialogs.
type Msg struct{ dlgMsg }

// Resized tells the open dialogs that the terminal size changed. Cols and Rows
// are the size of the text area inside the dialog box after the change (zero
// when no box fits).
type Resized struct {
	dlgMsg
	Cols, Rows int
}

// ToastReq asks the app to show a toast; the app adds the time.
type ToastReq struct {
	dlgMsg
	Level store.ToastLevel
	Text  string
}

// ModelsLoaded is the result of EffLoadModels. FavoritesKnown is false when the
// Core configuration could not be read; the favorites then stay as they were.
type ModelsLoaded struct {
	dlgMsg
	Providers      []wire.ProviderEntry
	Models         []wire.ModelEntry
	Favorites      []wire.ModelRef
	FavoritesKnown bool
}

// ModelsFailed reports a failed EffLoadModels.
type ModelsFailed struct {
	dlgMsg
	Err string
}

// FavoriteResult is the result of EffToggleFavorite. When Err is empty the Core
// confirmed the change and Favorites is the confirmed list.
type FavoriteResult struct {
	dlgMsg
	Ref       wire.ModelRef
	On        bool
	Favorites []wire.ModelRef
	Err       string
}

// AgentsLoaded is the result of EffLoadAgents.
type AgentsLoaded struct {
	dlgMsg
	Agents []wire.AgentEntry
}

// AgentsFailed reports a failed EffLoadAgents.
type AgentsFailed struct {
	dlgMsg
	Err string
}

// SessionsListed is the result of EffLoadSessionList.
type SessionsListed struct {
	dlgMsg
	Sessions []wire.SessionInfo
}

// SessionOp reports the outcome of a rename or delete of one session.
type SessionOp struct {
	dlgMsg
	Op        string // "rename" or "delete"
	SessionID string
	Title     string // new title after a rename
	Err       string
}

// StatusSection is one section of the status dialog.
type StatusSection struct {
	Name  string
	Lines []string
	Err   string
}

// StatusLoaded is the result of EffLoadStatus. A section that failed or timed
// out carries Err; the other sections keep their lines (Requirement 13.12).
type StatusLoaded struct {
	dlgMsg
	Sections []StatusSection
}

// ThemePreview asks the app to show a theme without saving it. Mode is light
// or dark, Name the theme name.
type ThemePreview struct {
	dlgMsg
	Mode string
	Name string
}

// Values reported in Result.Value by the core dialogs.
type (
	// ModelChoice is the model and effort picked in the model dialog. Notice is
	// non-empty when the effort changed because the model does not support the
	// current one (Requirement 6.14).
	ModelChoice struct {
		Ref    wire.ModelRef
		Effort string
		Notice string
	}
	// AgentChoice is the agent picked in the agent dialog.
	AgentChoice struct{ Name string }
	// SessionPick is the session chosen in the session list.
	SessionPick struct{ ID string }
	// ThemePick is the theme choice. Setting is light, dark or system for a
	// mode row and empty for a named theme.
	ThemePick struct {
		Setting string
		Name    string
	}
	// MessageAction is the action chosen in the message dialog.
	MessageAction struct {
		Action    string // copy, revert, fork or raw
		SessionID string
		MessageID string
	}
)

// emitter collects an Emission; dialogs embed it.
type emitter struct{ em Emission }

func (e *emitter) emit(msgs ...any) { e.em.Msgs = append(e.em.Msgs, msgs...) }

func (e *emitter) effect(kind store.EffectKind, kv ...string) {
	e.em.Effects = append(e.em.Effects, store.NewEffect(kind, kv...))
}

func (e *emitter) toast(level store.ToastLevel, text string) {
	e.emit(ToastReq{Level: level, Text: text})
}

// Drain implements Emitter.
func (e *emitter) Drain() Emission {
	out := e.em
	e.em = Emission{}
	return out
}
