package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Effect kinds of the Session_View. Args per kind are listed beside each.
const (
	EffSessionNew       store.EffectKind = "session_new"        // (none)
	EffSessionRename    store.EffectKind = "session_rename"     // session_id, title
	EffSessionDelete    store.EffectKind = "session_delete"     // session_id
	EffSessionFork      store.EffectKind = "session_fork"       // session_id, message_id
	EffSessionRevert    store.EffectKind = "session_revert"     // session_id, message_id
	EffSessionUnrevert  store.EffectKind = "session_unrevert"   // session_id
	EffSessionCompact   store.EffectKind = "session_compact"    // session_id
	EffSessionInterrupt store.EffectKind = "session_interrupt"  // session_id, confirm
	EffSessionExport    store.EffectKind = "session_export"     // session_id
	EffSessionSubmit    store.EffectKind = "session_submit"     // session_id, text, agent, provider, model, effort
	EffQuestionDismiss  store.EffectKind = "question_dismiss"   // session_id, id
	EffSessionLoadTimer store.EffectKind = "session_load_timer" // session_id
)

// SessionLoadDelay is how long a session load runs before the Timeline shows a
// loading indicator (Requirement 17.7).
const SessionLoadDelay = time.Second

// SessionOp names the operation a SessionOpResult reports.
type SessionOp string

// Session operations.
const (
	OpNew      SessionOp = "new"
	OpRename   SessionOp = "rename"
	OpDelete   SessionOp = "delete"
	OpFork     SessionOp = "fork"
	OpRevert   SessionOp = "revert"
	OpUnrevert SessionOp = "unrevert"
	OpCompact  SessionOp = "compact"
	OpExport   SessionOp = "export"
	OpSubmit   SessionOp = "submit"
)

// SessionOpResult reports the outcome of a session effect to the views. Err is
// empty on success. Failures also come with an error toast.
type SessionOpResult struct {
	Op        SessionOp
	SessionID string
	MessageID string
	Info      wire.SessionInfo
	Path      string // export: absolute path of the written file
	Text      string // submit: the submitted text
	Err       string
}

// LoadingElapsed reports that a session load has run for SessionLoadDelay.
type LoadingElapsed struct{ SessionID string }

// SessionAPI is the part of *api.Client the session effects use.
type SessionAPI interface {
	CreateSession(ctx context.Context, in api.CreateSession) (wire.SessionInfo, error)
	Rename(ctx context.Context, sessionID, title string) (wire.SessionInfo, error)
	Delete(ctx context.Context, sessionID string) error
	Fork(ctx context.Context, sessionID, messageID string) (wire.SessionInfo, error)
	Revert(ctx context.Context, sessionID, messageID string, files bool) (wire.SessionInfo, error)
	Unrevert(ctx context.Context, sessionID string) (wire.SessionInfo, error)
	Compact(ctx context.Context, sessionID string) error
	Interrupt(ctx context.Context, sessionID string) error
	Export(ctx context.Context, sessionID string) (api.SessionExport, error)
	Prompt(ctx context.Context, sessionID string, in wire.PromptRequest) error
	Shell(ctx context.Context, sessionID, cmd string) error
	Command(ctx context.Context, sessionID, name, args string) error
	Commands(ctx context.Context, sessionID string) ([]api.CommandInfo, error)
	DismissQuestion(ctx context.Context, sessionID, questionID, message string) error
}

var _ SessionAPI = (*api.Client)(nil)

// SessionEffects configures RegisterSessionEffects.
type SessionEffects struct {
	API SessionAPI
	// Dir is the working directory export files are written to.
	Dir string
}

// RegisterSessionEffects adds the session effect handlers to r.Custom.
func RegisterSessionEffects(r *Runner, cfg SessionEffects) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	h := &sessionHandlers{r: r, SessionEffects: cfg}
	for kind, f := range map[store.EffectKind]func(context.Context, store.Effect) []any{
		EffSessionNew:       h.newSession,
		EffSessionRename:    h.rename,
		EffSessionDelete:    h.del,
		EffSessionFork:      h.fork,
		EffSessionRevert:    h.revert,
		EffSessionUnrevert:  h.unrevert,
		EffSessionCompact:   h.compact,
		EffSessionInterrupt: h.interrupt,
		EffSessionExport:    h.export,
		EffSessionSubmit:    h.submit,
		EffQuestionDismiss:  h.dismiss,
		EffSessionLoadTimer: h.loadTimer,
	} {
		r.Custom[kind] = f
	}
}

type sessionHandlers struct {
	r *Runner
	SessionEffects
}

func (h *sessionHandlers) fail(op SessionOp, e store.Effect, what string, err error) []any {
	res := SessionOpResult{Op: op, SessionID: e.Args["session_id"], MessageID: e.Args["message_id"], Err: err.Error()}
	out := []any{res}
	if d, ok := dialogResult(op, e, "", err.Error()); ok {
		out = append(out, d)
	}
	return append(out, h.r.errToast(what, err)...)
}

func (h *sessionHandlers) info(op SessionOp, e store.Effect, in wire.SessionInfo, more ...any) []any {
	out := []any{SessionOpResult{Op: op, SessionID: e.Args["session_id"], MessageID: e.Args["message_id"], Info: in}}
	return append(out, more...)
}

// dialogResult is the message the core dialogs wait for after a rename or delete.
func dialogResult(op SessionOp, e store.Effect, title, errText string) (dialogs.SessionOp, bool) {
	if op != OpRename && op != OpDelete {
		return dialogs.SessionOp{}, false
	}
	return dialogs.SessionOp{Op: string(op), SessionID: e.Args["session_id"], Title: title, Err: errText}, true
}

func (h *sessionHandlers) updated(in wire.SessionInfo) store.Msg {
	return store.SessionUpdated{Data: wire.SessionData{Session: in}}
}

func (h *sessionHandlers) opened(in wire.SessionInfo) []any {
	return []any{
		store.SessionCreated{Data: wire.SessionData{Session: in}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: in.ID}},
	}
}

func (h *sessionHandlers) newSession(ctx context.Context, e store.Effect) []any {
	in, err := h.API.CreateSession(ctx, api.CreateSession{})
	if err != nil {
		return h.fail(OpNew, e, "Could not create the session", err)
	}
	return h.info(OpNew, e, in, h.opened(in)...)
}

func (h *sessionHandlers) rename(ctx context.Context, e store.Effect) []any {
	in, err := h.API.Rename(ctx, e.Args["session_id"], e.Args["title"])
	if err != nil {
		return h.fail(OpRename, e, "Could not rename the session", err)
	}
	d, _ := dialogResult(OpRename, e, in.Title, "")
	return h.info(OpRename, e, in, h.updated(in), d)
}

func (h *sessionHandlers) del(ctx context.Context, e store.Effect) []any {
	id := e.Args["session_id"]
	if err := h.API.Delete(ctx, id); err != nil {
		return h.fail(OpDelete, e, "Could not delete the session", err)
	}
	// The reducer returns to Home when the deleted session is open.
	d, _ := dialogResult(OpDelete, e, "", "")
	return h.info(OpDelete, e, wire.SessionInfo{ID: id}, d,
		store.SessionDeleted{Data: wire.SessionDeletedData{SessionID: id}},
		store.ToastShown{Level: store.ToastSuccess, Text: "Session deleted", At: h.r.now()})
}

func (h *sessionHandlers) fork(ctx context.Context, e store.Effect) []any {
	in, err := h.API.Fork(ctx, e.Args["session_id"], e.Args["message_id"])
	if err != nil {
		return h.fail(OpFork, e, "Could not fork the session", err)
	}
	return h.info(OpFork, e, in, h.opened(in)...)
}

func (h *sessionHandlers) revert(ctx context.Context, e store.Effect) []any {
	in, err := h.API.Revert(ctx, e.Args["session_id"], e.Args["message_id"], true)
	if err != nil {
		return h.fail(OpRevert, e, "Could not revert the session", err)
	}
	return h.info(OpRevert, e, in, h.updated(in))
}

func (h *sessionHandlers) unrevert(ctx context.Context, e store.Effect) []any {
	in, err := h.API.Unrevert(ctx, e.Args["session_id"])
	if err != nil {
		return h.fail(OpUnrevert, e, "Could not restore the reverted messages", err)
	}
	return h.info(OpUnrevert, e, in, h.updated(in))
}

func (h *sessionHandlers) compact(ctx context.Context, e store.Effect) []any {
	if err := h.API.Compact(ctx, e.Args["session_id"]); err != nil {
		// The failure is an error row in the Timeline, not a toast (Requirement 9.15).
		return []any{SessionOpResult{Op: OpCompact, SessionID: e.Args["session_id"], Err: err.Error()}}
	}
	return []any{SessionOpResult{Op: OpCompact, SessionID: e.Args["session_id"]}}
}

func (h *sessionHandlers) interrupt(ctx context.Context, e store.Effect) []any {
	if err := h.API.Interrupt(ctx, e.Args["session_id"]); err != nil {
		return h.r.errToast("Could not interrupt the session", err)
	}
	return nil
}

func (h *sessionHandlers) dismiss(ctx context.Context, e store.Effect) []any {
	if err := h.API.DismissQuestion(ctx, e.Args["session_id"], e.Args["id"], ""); err != nil {
		return h.r.errToast("Could not dismiss the question", err)
	}
	return nil
}

func (h *sessionHandlers) loadTimer(ctx context.Context, e store.Effect) []any {
	if err := h.r.sleep(ctx, SessionLoadDelay); err != nil {
		return nil
	}
	return []any{LoadingElapsed{SessionID: e.Args["session_id"]}}
}

// export writes the transcript to a temp file in the working directory and
// renames it into place, so a failure never leaves a partial file
// (Requirement 9.19).
func (h *sessionHandlers) export(ctx context.Context, e store.Effect) []any {
	id := e.Args["session_id"]
	ex, err := h.API.Export(ctx, id)
	if err != nil {
		return h.fail(OpExport, e, "Could not export the session", err)
	}
	data, err := json.MarshalIndent(ex, "", "  ")
	if err != nil {
		return h.fail(OpExport, e, "Could not export the session", err)
	}
	dir := h.Dir
	if dir == "" {
		dir = "."
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return h.fail(OpExport, e, "Could not export the session", err)
	}
	path, err := writeNewFile(dir, "bellu-session-"+safeName(id), ".json", data)
	if err != nil {
		return h.fail(OpExport, e, "Could not write the export file", err)
	}
	return []any{SessionOpResult{Op: OpExport, SessionID: id, Path: path},
		store.ToastShown{Level: store.ToastSuccess, Text: "Exported to " + path, At: h.r.now()}}
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '_'
	}, s)
}

// writeNewFile writes data to a new file dir/base+ext (base-2, base-3, ... when
// taken): a temp file in dir first, then a rename. The temp file is removed on
// every failure.
func writeNewFile(dir, base, ext string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, ".bellu-export-*.tmp")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	fail := func(err error) (string, error) {
		_ = tmp.Close()
		_ = os.Remove(name)
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	for n := 1; n < 1000; n++ {
		target := filepath.Join(dir, base+ext)
		if n > 1 {
			target = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, n, ext))
		}
		// Link fails when the target exists, so an existing file is never replaced.
		if err := os.Link(name, target); err != nil {
			if os.IsExist(err) {
				continue
			}
			// No hard links (some file systems): fall back to a checked rename.
			if _, statErr := os.Lstat(target); statErr == nil {
				continue
			}
			if rerr := os.Rename(name, target); rerr != nil {
				_ = os.Remove(name)
				return "", rerr
			}
			return target, nil
		}
		_ = os.Remove(name)
		return target, nil
	}
	_ = os.Remove(name)
	return "", fmt.Errorf("no free file name for %s", base)
}

// submit sends the composer text: a shell command, a slash command or a prompt.
func (h *sessionHandlers) submit(ctx context.Context, e store.Effect) []any {
	id := e.Args["session_id"]
	text := e.Args["text"]
	in := composer.NewInput()
	in.SetText(text)
	var known []string
	if strings.HasPrefix(text, "/") {
		if cmds, err := h.API.Commands(ctx, id); err == nil {
			for _, c := range cmds {
				known = append(known, c.Name)
			}
		}
	}
	adapter := coreAdapter{h.API, id, e.Args}
	var out composer.Outcome
	if strings.TrimSpace(text) == "" && e.Args["files"] != "" {
		// An attachment alone is a prompt (Requirement 5.2).
		out = composer.Outcome{Action: composer.ActionPrompt, Err: adapter.Prompt(ctx, composer.PromptRequest{Text: text})}
	} else {
		out = composer.Submit(ctx, in, adapter, known)
	}
	res := SessionOpResult{Op: OpSubmit, SessionID: id, Text: text}
	if out.Err != nil {
		res.Err = out.Err.Error()
		return append([]any{res}, h.r.errToast("The prompt was not sent", out.Err)...)
	}
	return []any{res}
}

type coreAdapter struct {
	api  SessionAPI
	id   string
	args map[string]string
}

func (c coreAdapter) Prompt(ctx context.Context, req composer.PromptRequest) error {
	body := wire.PromptRequest{Text: req.Text, Agent: c.args["agent"], ReasoningEffort: c.args["effort"], Delivery: c.args["delivery"]}
	if raw := c.args["files"]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &body.Files)
	}
	if raw := c.args["agents"]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &body.Agents)
	}
	if c.args["provider"] != "" && c.args["model"] != "" {
		body.Model = &wire.ModelRef{ProviderID: c.args["provider"], ModelID: c.args["model"]}
	}
	return c.api.Prompt(ctx, c.id, body)
}
func (c coreAdapter) Shell(ctx context.Context, cmd string) error { return c.api.Shell(ctx, c.id, cmd) }
func (c coreAdapter) Command(ctx context.Context, name, args string) error {
	return c.api.Command(ctx, c.id, name, args)
}
