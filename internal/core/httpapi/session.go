package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/google/jsonschema-go/jsonschema"
)

// SessionInfo is a stored session plus whether a turn is running.
type SessionInfo struct {
	session.Session
	Busy bool `json:"busy"`
	// DirectoryMissing is true while the folder the session works in does
	// not exist on disk.
	DirectoryMissing bool `json:"directory_missing,omitempty"`
}

// SessionListQuery selects the project of GET /api/session.
type SessionListQuery struct {
	Project string `json:"project,omitempty" jsonschema:"Project id; defaults to the project of the working directory"`
	All     bool   `json:"all,omitempty" jsonschema:"List the sessions of every project; project is then ignored"`
}

// SessionCreateRequest is the body of POST /api/session.
type SessionCreateRequest struct {
	ProjectID string            `json:"project_id,omitempty" jsonschema:"Project id; defaults to the project of the working directory"`
	Title     *string           `json:"title,omitempty" jsonschema:"1 to 256 characters after trimming; a default title is used when omitted"`
	Agent     string            `json:"agent,omitempty"`
	Model     *session.ModelRef `json:"model,omitempty"`
}

// SessionUpdateRequest is the body of PATCH /api/session/{id}.
type SessionUpdateRequest struct {
	Title string `json:"title" jsonschema:"1 to 256 characters after trimming"`
}

// SessionForkRequest is the body of POST /api/session/{id}/fork.
type SessionForkRequest struct {
	MessageID string `json:"message_id,omitempty" jsonschema:"Copy the history before this message; empty copies all settled messages"`
}

// SessionRevertRequest is the body of POST /api/session/{id}/revert.
type SessionRevertRequest struct {
	MessageID string `json:"message_id" jsonschema:"Hide this message and every later one"`
	Files     *bool  `json:"files,omitempty" jsonschema:"Restore the files later steps changed; default true. False only hides messages"`
}

// PromptRequest is the body of POST /api/session/{id}/prompt.
type PromptRequest struct {
	Text     string            `json:"text" jsonschema:"The user message"`
	Agent    string            `json:"agent,omitempty" jsonschema:"Agent for this turn; defaults to the session agent"`
	Model    *session.ModelRef `json:"model,omitempty" jsonschema:"Switches the session to this model; without it the session, agent or default model is used"`
	Delivery string            `json:"delivery,omitempty" jsonschema:"While a turn runs: steer (default) joins it at its next step, queue starts a turn after it completes"`
	Skills   []string          `json:"skills,omitempty" jsonschema:"Enabled skills whose bodies are added to the message; an unknown name answers 400"`
	Agents   []string          `json:"agents,omitempty" jsonschema:"Subagents the model is told to consider delegating to; an unknown name answers 400"`
	Files    []FileRef         `json:"files,omitempty" jsonschema:"Files attached to the message, one attachment part each, in order"`
	// ReasoningEffort is a pointer so an omitted field differs from "".
	ReasoningEffort *string `json:"reasoning_effort,omitempty" jsonschema:"Reasoning effort for this prompt: off, low, medium or high. Omitted: medium for reasoning models"`
}

// SessionResumeRequest is the body of POST /api/session/{id}/resume.
type SessionResumeRequest struct {
	Agent string `json:"agent,omitempty" jsonschema:"Agent for the resumed turn; defaults to the session agent"`
}

// SessionCompactRequest is the body of POST /api/session/{id}/compact.
type SessionCompactRequest struct {
	Delivery string `json:"delivery,omitempty" jsonschema:"While a turn runs: steer (default) compacts at its next step, queue after it completes"`
}

// CompactAccepted is the 202 response of a compaction request.
type CompactAccepted struct {
	InboxID string `json:"inbox_id" jsonschema:"The stored compact Inbox item"`
}

// PromptAccepted is the 202 response of a prompt or a resume.
type PromptAccepted struct {
	InboxID string `json:"inbox_id,omitempty" jsonschema:"The stored Inbox item; always set for a prompt, empty for a resume that delivered no item"`
	// MessageID and TurnID are set when a turn started at once.
	MessageID string `json:"message_id,omitempty" jsonschema:"The user message that started the turn"`
	TurnID    string `json:"turn_id,omitempty" jsonschema:"The turn that started; empty when the prompt waits in the Inbox"`
}

func titleRefine(req, _ *jsonschema.Schema) {
	one, max := 1, session.MaxTitleLen
	if t := req.Properties["title"]; t != nil {
		t.MinLength, t.MaxLength = &one, &max
	}
}

func init() {
	declare(
		contract.Op{ID: "session.list", Method: "GET", Path: "/api/session", Query: SessionListQuery{},
			Response: map[int]any{200: DataList[SessionInfo]{}}, Errors: []int{400}},
		contract.Op{ID: "session.create", Method: "POST", Path: "/api/session", Request: SessionCreateRequest{},
			Response: map[int]any{201: SessionInfo{}}, Errors: []int{400, 404},
			Refine: titleRefine},
		contract.Op{ID: "session.get", Method: "GET", Path: "/api/session/{id}",
			Response: map[int]any{200: SessionInfo{}}, Errors: []int{404}},
		contract.Op{ID: "session.update", Method: "PATCH", Path: "/api/session/{id}", Request: SessionUpdateRequest{},
			Response: map[int]any{200: SessionInfo{}}, Errors: []int{400, 404}, Refine: titleRefine},
		contract.Op{ID: "session.delete", Method: "DELETE", Path: "/api/session/{id}",
			Response: map[int]any{204: nil}, Errors: []int{404}},
		contract.Op{ID: "session.fork", Method: "POST", Path: "/api/session/{id}/fork", Request: SessionForkRequest{},
			Response: map[int]any{201: SessionInfo{}}, Errors: []int{400, 404}},
		contract.Op{ID: "session.unrevert", Method: "POST", Path: "/api/session/{id}/unrevert",
			Response: map[int]any{200: SessionInfo{}}, Errors: []int{404, 409}},
		contract.Op{ID: "session.revert", Method: "POST", Path: "/api/session/{id}/revert", Request: SessionRevertRequest{},
			Response: map[int]any{200: SessionInfo{}}, Errors: []int{400, 404, 409},
			Refine: func(req, _ *jsonschema.Schema) {
				one := 1
				req.Properties["message_id"].MinLength = &one
			}},
		contract.Op{ID: "session.prompt", Method: "POST", Path: "/api/session/{id}/prompt", Request: PromptRequest{},
			Response: map[int]any{202: PromptAccepted{}}, Errors: []int{400, 403, 404, 409},
			Refine: func(req, _ *jsonschema.Schema) {
				one := 1
				req.Properties["text"].MinLength = &one
				deliveryEnum(req)
				fileRefEnum(req)
			}},
		contract.Op{ID: "session.resume", Method: "POST", Path: "/api/session/{id}/resume", Request: SessionResumeRequest{},
			Response: map[int]any{202: PromptAccepted{}}, Errors: []int{400, 404, 409}},
		contract.Op{ID: "session.compact", Method: "POST", Path: "/api/session/{id}/compact", Request: SessionCompactRequest{},
			Response: map[int]any{202: CompactAccepted{}}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) { deliveryEnum(req) }},
		contract.Op{ID: "session.interrupt", Method: "POST", Path: "/api/session/{id}/interrupt",
			Response: map[int]any{204: nil}, Errors: []int{404}},
	)
}

func (c *Core) info(s session.Session) SessionInfo {
	return SessionInfo{Session: s, Busy: c.busy(s.ID), DirectoryMissing: dirMissing(c.sessionRoot(s))}
}

// dirMissing reports whether dir is set and does not exist.
func dirMissing(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(dir)
	return errors.Is(err, fs.ErrNotExist)
}

func (c *Core) sessionList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[SessionListQuery](r)
	if err != nil {
		return err
	}
	project := q.Project
	if project == "" {
		project = c.d.ProjectID
	}
	var items []session.Session
	if q.All {
		items, err = c.d.Store.ListAllSessions(r.Context())
	} else {
		items, err = c.d.Store.ListSessions(r.Context(), project)
	}
	if err != nil {
		return err
	}
	out := make([]SessionInfo, len(items))
	for i, s := range items {
		out[i] = c.info(s)
	}
	return ok(w, http.StatusOK, list(out))
}

func (c *Core) sessionCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SessionCreateRequest](r)
	if err != nil {
		return err
	}
	if req.Title != nil {
		t, err := session.ValidateTitle(*req.Title)
		if err != nil {
			return err
		}
		req.Title = &t
	}
	project := req.ProjectID
	if project == "" {
		project = c.d.ProjectID
	}
	if req.Agent != "" {
		if _, err := agent.Resolve(c.cfg(), req.Agent); err != nil {
			return err
		}
	}
	// A session of another project works in that project's folder, set in
	// the same insert as the session.
	root := ""
	if project != c.d.ProjectID {
		p, err := c.d.Store.GetProject(r.Context(), project)
		if err != nil {
			return err
		}
		if dirMissing(p.Root) {
			return &codedError{code: CodeConflict, message: "the folder of the project is missing: " + p.Root}
		}
		root = p.Root
	}
	s, err := c.d.Store.CreateSession(r.Context(), session.CreateSession{
		ProjectID: project, Title: req.Title, Agent: req.Agent, Model: req.Model, Directory: root,
	})
	if err != nil {
		return err
	}
	touched, err := c.d.Store.TouchProject(r.Context(), project)
	if err != nil && !errors.Is(err, session.ErrNotFound) {
		return err
	}
	if err == nil {
		c.publishProject(c.projectInfo(touched))
	}
	return ok(w, http.StatusCreated, c.info(s))
}

func (c *Core) sessionGet(w http.ResponseWriter, r *http.Request) error {
	s, err := c.d.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, c.info(s))
}

func (c *Core) sessionUpdate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SessionUpdateRequest](r)
	if err != nil {
		return err
	}
	s, err := c.d.Store.RenameSession(r.Context(), r.PathValue("id"), req.Title)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, c.info(s))
}

// stopTurn stops the background work of a session, aborts its running
// turn, waits for it to settle and forgets the runner.
func (c *Core) stopTurn(id string) {
	rn, found := c.existingRunner(id)
	if !found {
		return
	}
	rn.StopPrecompute()
	if rn.Interrupt() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*agent.AbortGrace)
		_ = rn.Wait(ctx)
		cancel()
	}
	c.dropRunner(id)
}

func (c *Core) sessionDelete(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := c.d.Store.GetSession(r.Context(), id); err != nil {
		return err
	}
	if c.d.Subagents != nil {
		c.d.Subagents.StopChildren(id)
	}
	c.stopTurn(id)
	if err := c.d.Store.DeleteSession(r.Context(), id); err != nil {
		return err
	}
	c.removeUploads(id)
	if c.d.Shells != nil {
		c.d.Shells.KillSession(id)
	}
	return noContent(w)
}

func (c *Core) sessionFork(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SessionForkRequest](r)
	if err != nil {
		return err
	}
	s, err := c.d.Store.ForkSession(r.Context(), r.PathValue("id"), req.MessageID)
	if err != nil {
		return err
	}
	return ok(w, http.StatusCreated, c.info(s))
}

func (c *Core) sessionRevert(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SessionRevertRequest](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if c.busy(id) {
		return agent.ErrBusy
	}
	files := req.Files == nil || *req.Files
	s, err := c.reverter(r.Context(), id).Revert(r.Context(), id, req.MessageID, files)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, c.info(s))
}

func (c *Core) sessionUnrevert(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if c.busy(id) {
		return agent.ErrBusy
	}
	s, err := c.reverter(r.Context(), id).Unrevert(r.Context(), id)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, c.info(s))
}

func (c *Core) sessionInterrupt(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := c.d.Store.GetSession(r.Context(), id); err != nil {
		return err
	}
	if rn, found := c.existingRunner(id); found {
		rn.Interrupt() // false and no change when no turn runs
	}
	// Stopping a session stops the subagents it started in the background.
	if c.d.Subagents != nil {
		c.d.Subagents.StopChildren(id)
	}
	return noContent(w)
}

func (c *Core) sessionPrompt(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(r.Context(), id)
	if err != nil {
		return err
	}
	req, err := DecodeBody[PromptRequest](r)
	if err != nil {
		return err
	}
	acc, err := c.submitPrompt(r.Context(), sess, req)
	if err != nil {
		return err
	}
	return ok(w, http.StatusAccepted, acc)
}

// sessionResume continues an idle session: pending steer items and the
// oldest queued item start a turn, or with none pending one more step runs
// on the current history. 409 while a turn runs.
func (c *Core) sessionResume(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(r.Context(), id)
	if err != nil {
		return err
	}
	req, err := DecodeBody[SessionResumeRequest](r)
	if err != nil {
		return err
	}
	name := req.Agent
	if name == "" {
		name = sess.Agent
	}
	ag, err := agent.Resolve(c.cfg(), name)
	if err != nil {
		return err
	}
	in := agent.PromptInput{Agent: ag, Resolve: agent.TurnResolve(c.resolver(), c.d.Store, id, ag.Model)}
	info, err := c.runner(id).Resume(r.Context(), in)
	if err != nil {
		return err
	}
	return ok(w, http.StatusAccepted, PromptAccepted{InboxID: info.InboxID, MessageID: info.MessageID, TurnID: info.TurnID})
}

// sessionCompact stores a manual compaction request in the Inbox. It runs
// at once when the session is idle (committing a staged revert first) and
// at the next step boundary of a running turn.
func (c *Core) sessionCompact(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	sess, err := c.d.Store.GetSession(r.Context(), id)
	if err != nil {
		return err
	}
	req, err := DecodeBody[SessionCompactRequest](r)
	if err != nil {
		return err
	}
	ag, err := agent.Resolve(c.cfg(), sess.Agent)
	if err != nil {
		return err
	}
	in := agent.PromptInput{Agent: ag, Resolve: agent.TurnResolve(c.resolver(), c.d.Store, id, ag.Model)}
	info, err := c.runner(id).Compact(r.Context(), in, req.Delivery)
	if err != nil {
		return err
	}
	return ok(w, http.StatusAccepted, CompactAccepted{InboxID: info.InboxID})
}

// checkProvider rejects a turn for an unknown provider, or for one that
// needs credentials and has none, before any request is sent.
func (c *Core) checkProvider(pid, mid string) error {
	if c.d.Providers == nil {
		return nil
	}
	p, found := c.d.Providers.Get(pid)
	if !found {
		return invalid("body.model.provider_id", "unknown_provider")
	}
	if p.NeedsCredentials() && (c.d.Credentials == nil || !c.d.Credentials.HasCredentials(pid)) {
		return provider.NewError(pid, mid, 0, provider.KindAuth, "no credentials stored for provider "+pid)
	}
	return nil
}
