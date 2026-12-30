package home

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// EffStart is the effect that creates a session and sends the first prompt.
// Args: text, agent, provider_id, model_id, effort.
const EffStart store.EffectKind = "home_start"

// Started reports that the first prompt of a new session was accepted. The
// view clears the shared composer before the route changes to the session.
type Started struct{ Text string }

// StartTimeout bounds session creation plus the first prompt.
const StartTimeout = 30 * time.Second

// Core is the part of the Core client the Home_View uses.
type Core interface {
	CreateSession(ctx context.Context, in api.CreateSession) (wire.SessionInfo, error)
	Prompt(ctx context.Context, sessionID string, in wire.PromptRequest) error
}

var _ Core = (*api.Client)(nil)

// Scope names the current project. Sessions are matched by ProjectID when it
// is set, otherwise by Path against the session directory. With both empty the
// list is not filtered.
type Scope struct {
	ProjectID string
	Path      string
}

func (s Scope) any() bool { return s.ProjectID != "" || s.Path != "" }

func (s Scope) match(in wire.SessionInfo) bool {
	if !s.any() {
		return true
	}
	if s.ProjectID != "" {
		return in.ProjectID == s.ProjectID
	}
	return in.Directory == s.Path
}

type startResult struct {
	ok bool
	// keep means the session was created but the prompt was not sent: the
	// composer keeps its text and chips (Requirement 21.48).
	keep bool
	text string
	err  string
}

// Controller holds the state the Home_View shares with effect goroutines. All
// fields are guarded by mu.
type Controller struct {
	core  Core
	scope Scope
	now   func() time.Time

	mu         sync.Mutex
	loaded     bool
	loadErr    string
	loading    bool
	ids        map[string]bool
	created    map[string]bool
	pending    *wire.SessionInfo // created, but the first prompt failed
	pendingFor string
	result     *startResult
}

// NewController creates the controller. now may be nil.
func NewController(core Core, scope Scope, now func() time.Time) *Controller {
	if now == nil {
		now = time.Now
	}
	return &Controller{core: core, scope: scope, now: now, ids: map[string]bool{}, created: map[string]bool{}}
}

// Register installs the effect handler and the session list hook on r.
func (c *Controller) Register(r *app.Runner) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[EffStart] = c.start
	r.OnSessions = c.onSessions
}

func (c *Controller) onSessions(list []wire.SessionInfo, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loading = false
	if err != nil {
		c.loadErr = err.Error()
		return
	}
	c.loadErr, c.loaded = "", true
	ids := make(map[string]bool, len(list))
	for _, in := range list {
		if c.scope.match(in) {
			ids[in.ID] = true
		}
	}
	for id := range c.created {
		ids[id] = true // created here, possibly not in the list yet
	}
	c.ids = ids
}

type listState struct {
	loaded, loading bool
	err             string
	has             func(id string) bool
}

func (c *Controller) listState() listState {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make(map[string]bool, len(c.ids))
	for k, v := range c.ids {
		ids[k] = v
	}
	return listState{loaded: c.loaded, loading: c.loading, err: c.loadErr, has: func(id string) bool { return ids[id] }}
}

func (c *Controller) beginLoad() {
	c.mu.Lock()
	c.loading, c.loadErr = true, ""
	c.mu.Unlock()
}

func (c *Controller) take() *startResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.result
	c.result = nil
	return r
}

func (c *Controller) finish(r startResult) []any {
	c.mu.Lock()
	c.result = &r
	c.mu.Unlock()
	if r.ok {
		return nil
	}
	return []any{store.ToastShown{Level: store.ToastError, Text: store.ErrorToastText(r.err), At: c.now().UnixMilli()}}
}

// start creates the session (reusing one whose first prompt failed for the
// same text) and sends the prompt. The result is read by the view on its next
// call, so the prompt text is cleared only after success (Requirement 3.8).
func (c *Controller) start(ctx context.Context, e store.Effect) []any {
	a := e.Args
	text := a["text"]
	ctx, cancel := context.WithTimeout(ctx, StartTimeout)
	defer cancel()
	var model *wire.ModelRef
	if a["provider_id"] != "" && a["model_id"] != "" {
		model = &wire.ModelRef{ProviderID: a["provider_id"], ModelID: a["model_id"]}
	}
	c.mu.Lock()
	var info wire.SessionInfo
	have := c.pending != nil && c.pendingFor == text
	if have {
		info = *c.pending
	}
	c.mu.Unlock()
	if !have {
		var err error
		info, err = c.core.CreateSession(ctx, api.CreateSession{ProjectID: c.scope.ProjectID, Agent: a["agent"], Model: model})
		if err != nil {
			return c.finish(startResult{text: text, err: "Could not create the session: " + err.Error()})
		}
	}
	req := wire.PromptRequest{Text: text, Agent: a["agent"], Model: model, ReasoningEffort: a["effort"]}
	if raw := a["files"]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &req.Files)
	}
	if raw := a["pending"]; raw != "" {
		files, failed := c.uploadPending(ctx, info, raw)
		if failed != nil {
			return failed
		}
		req.Files = append(req.Files, files...)
	}
	if raw := a["agents"]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &req.Agents)
	}
	err := c.core.Prompt(ctx, info.ID, req)
	if err != nil {
		c.mu.Lock()
		c.pending, c.pendingFor = &info, text
		c.mu.Unlock()
		return c.finish(startResult{text: text, err: "Could not send the first message: " + err.Error()})
	}
	c.mu.Lock()
	c.pending, c.pendingFor = nil, ""
	c.ids[info.ID], c.created[info.ID] = true, true
	c.mu.Unlock()
	out := c.finish(startResult{ok: true, text: text})
	return append(out, Started{Text: text},
		store.SessionCreated{Data: wire.SessionData{Session: info}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: info.ID}})
}

// uploader is the part of the Core client that uploads a file.
type uploader interface {
	Upload(ctx context.Context, sessionID, name, mime string, r io.Reader) (api.Attachment, error)
}

type coreUploader struct {
	up  uploader
	sid string
}

func (u coreUploader) Upload(ctx context.Context, name, mime string, data []byte) (composer.Attachment, error) {
	a, err := u.up.Upload(ctx, u.sid, name, mime, bytes.NewReader(data))
	if err != nil {
		return composer.Attachment{}, err
	}
	return composer.Attachment{Name: a.Name, Ref: a.ID, Mime: a.Mime}, nil
}

// uploadPending uploads the pending attachments of the first prompt to the
// session that was just created, in order, and returns the file parts to send.
// When one fails the prompt is not sent: the session opens, the toast gives the
// reason and the composer keeps the text and the chips that are still pending
// (Requirement 21.48). failed is then the list of messages to return.
func (c *Controller) uploadPending(ctx context.Context, info wire.SessionInfo, raw string) (files []wire.FileRef, failed []any) {
	var list []composer.PendingAttachment
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, c.openAfterUploadFailure(info, composerui.PendingUploaded{Err: err.Error()})
	}
	up, ok := c.core.(uploader)
	if !ok {
		return nil, c.openAfterUploadFailure(info, composerui.PendingUploaded{Err: errors.New("the Core client cannot upload files").Error()})
	}
	res := composer.UploadPending(ctx, coreUploader{up: up, sid: info.ID}, list, nil)
	if res.Err != nil {
		return nil, c.openAfterUploadFailure(info, composerui.PendingUploaded{Done: res.Done, Failed: res.Failed.Name, Err: res.Err.Error()})
	}
	for _, p := range list {
		att := res.Done[p.ID]
		files = append(files, wire.FileRef{Kind: "upload", UploadID: att.Ref, Name: att.Name})
	}
	return files, nil
}

func (c *Controller) openAfterUploadFailure(info wire.SessionInfo, msg composerui.PendingUploaded) []any {
	c.mu.Lock()
	c.pending, c.pendingFor = nil, ""
	c.ids[info.ID], c.created[info.ID] = true, true
	c.mu.Unlock()
	c.finish(startResult{ok: true, keep: true})
	msg.Owner, msg.SessionID = composerui.OwnerSession, info.ID
	return []any{
		store.SessionCreated{Data: wire.SessionData{Session: info}},
		store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: info.ID}},
		msg, // shows the error toast and replaces the marks of what was uploaded
	}
}
