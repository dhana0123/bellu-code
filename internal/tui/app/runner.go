package app

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// EffectRunner executes one store.Effect and returns the messages that report
// the result. It may block (HTTP, a retry delay); the root runs it off the
// update loop. Tests inject a fake.
type EffectRunner interface {
	Run(ctx context.Context, e store.Effect) []any
}

// API is the part of *api.Client the effect runner uses. *api.Client satisfies
// it; tests pass a fake.
type API interface {
	Messages(ctx context.Context, sessionID string) ([]wire.MessageWithParts, error)
	Permissions(ctx context.Context) ([]wire.PermissionRequest, error)
	Questions(ctx context.Context) ([]wire.QuestionRequest, error)
	AllSessions(ctx context.Context) ([]wire.SessionInfo, error)
	ReplyPermission(ctx context.Context, sessionID, requestID string, reply wire.PermissionReply) error
	ReplyQuestion(ctx context.Context, sessionID, questionID string, answers [][]string) error
	PatchConfig(ctx context.Context, patch map[string]any) (api.Config, error)
}

var _ API = (*api.Client)(nil)

// PrefSaveTimeout bounds a preference write (Requirement 15.8).
const PrefSaveTimeout = 10 * time.Second

// Runner is the default EffectRunner. Effect kinds the store defines are
// handled here; later tasks add kinds through Custom.
type Runner struct {
	API API
	// Now returns the current time; nil uses time.Now.
	Now func() time.Time
	// Sleep waits for d or until ctx is done; nil uses a timer.
	Sleep func(ctx context.Context, d time.Duration) error
	// Notify raises a desktop notification; nil drops it.
	Notify func(title, body string)
	// SaveDraft persists the composer draft of a session; nil drops it.
	SaveDraft func(sessionID string)
	// OnSessions, when set, sees the outcome of every EffLoadSessions request
	// (err is nil on success). The Home view uses it for its error state.
	OnSessions func(list []wire.SessionInfo, err error)
	// Custom handles effect kinds the store does not define.
	Custom map[store.EffectKind]func(ctx context.Context, e store.Effect) []any
}

func (r *Runner) now() int64 {
	if r.Now != nil {
		return r.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func (r *Runner) sleep(ctx context.Context, d time.Duration) error {
	if r.Sleep != nil {
		return r.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func atoi(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

func (r *Runner) errToast(text string, err error) []any {
	if err != nil {
		text += ": " + err.Error()
	}
	return []any{store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText(text), At: r.now()}}
}

// Run implements EffectRunner. Effects that need no result return nil.
func (r *Runner) Run(ctx context.Context, e store.Effect) []any {
	a := e.Args
	switch e.Kind {
	case store.EffLoadMessages:
		return r.loadMessages(ctx, a["session_id"], 1)
	case store.EffRetryLoad:
		if err := r.sleep(ctx, time.Duration(atoi(a["delay_ms"], 0))*time.Millisecond); err != nil {
			return nil
		}
		return r.loadMessages(ctx, a["session_id"], atoi(a["attempt"], 2))
	case store.EffLoadPermissions:
		if list, err := r.API.Permissions(ctx); err == nil {
			return []any{store.PermissionsLoaded{Requests: list}}
		}
	case store.EffLoadQuestions:
		if list, err := r.API.Questions(ctx); err == nil {
			return []any{store.QuestionsLoaded{Requests: list}}
		}
	case store.EffLoadSessions:
		list, err := r.API.AllSessions(ctx)
		if r.OnSessions != nil && ctx.Err() == nil {
			r.OnSessions(list, err)
		}
		if err == nil {
			return []any{store.SessionsLoaded{Sessions: list}}
		}
	case store.EffExpireToast:
		if err := r.sleep(ctx, time.Duration(atoi(a["after_ms"], store.ToastTTLMS))*time.Millisecond); err != nil {
			return nil
		}
		return []any{store.ToastExpired{ID: atoi(a["toast_id"], -1)}}
	case store.EffReplyPermission:
		err := r.API.ReplyPermission(ctx, a["session_id"], a["id"], wire.PermissionReply{Reply: a["reply"], Message: a["message"]})
		if err != nil {
			return r.errToast("Could not send the permission reply", err)
		}
	case store.EffReplyQuestion:
		var answers [][]string
		if err := json.Unmarshal([]byte(a["answers"]), &answers); err != nil {
			return r.errToast("Could not read the answers", err)
		}
		if err := r.API.ReplyQuestion(ctx, a["session_id"], a["id"], answers); err != nil {
			return r.errToast("Could not send the answer", err)
		}
	case store.EffSavePrefs:
		return r.savePrefs(ctx, a["key"], a["value"])
	case store.EffNotify:
		if r.Notify != nil {
			r.Notify(a["title"], a["body"])
		}
	case store.EffSaveDraft:
		if r.SaveDraft != nil {
			r.SaveDraft(a["session_id"])
		}
	default:
		if f, ok := r.Custom[e.Kind]; ok {
			return f(ctx, e)
		}
		if f, ok := lookupEffect(e.Kind); ok {
			return f(ctx, r, e)
		}
	}
	return nil
}

func (r *Runner) loadMessages(ctx context.Context, id string, attempt int) []any {
	msgs, err := r.API.Messages(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return []any{store.MessagesLoadFailed{SessionID: id, Attempt: attempt, Reason: err.Error()}}
	}
	out := []any{store.MessagesLoaded{SessionID: id, Messages: msgs}}
	// The session record (title, model, token counts) feeds the header; the
	// reducer applies it once the session state exists.
	if sg, ok := r.API.(interface {
		Session(ctx context.Context, id string) (wire.SessionInfo, error)
	}); ok {
		if info, err := sg.Session(ctx, id); err == nil {
			out = append(out, store.SessionUpdated{Data: wire.SessionData{Session: info}})
		}
	}
	return out
}

// savePrefs writes one key of the tui section through the Core config
// endpoint. On failure or timeout the notice says the preference was not saved
// and the caller keeps the previous value (Requirement 15.8).
func (r *Runner) savePrefs(ctx context.Context, key, value string) []any {
	ctx, cancel := context.WithTimeout(ctx, PrefSaveTimeout)
	defer cancel()
	var v any = value
	var decoded any
	if json.Unmarshal([]byte(value), &decoded) == nil {
		v = decoded
	}
	if _, err := r.API.PatchConfig(ctx, map[string]any{"tui": map[string]any{key: v}}); err != nil {
		return r.errToast("Preference "+key+" was not saved", err)
	}
	return nil
}
