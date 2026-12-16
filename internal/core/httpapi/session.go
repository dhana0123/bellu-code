package httpapi

import (
	"context"
	"net/http"
	"strings"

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
}

// SessionListQuery selects the project of GET /api/session.
type SessionListQuery struct {
	Project string `json:"project,omitempty" jsonschema:"Project id; defaults to the project of the working directory"`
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
	MessageID string `json:"message_id"`
}

// PromptRequest is the body of POST /api/session/{id}/prompt.
type PromptRequest struct {
	Text  string            `json:"text" jsonschema:"The user message"`
	Agent string            `json:"agent,omitempty" jsonschema:"Agent for this turn; defaults to the session agent"`
	Model *session.ModelRef `json:"model,omitempty" jsonschema:"Model for this turn; defaults to the agent, session or configured model"`
}

// PromptAccepted is the 202 response of a prompt.
type PromptAccepted struct {
	MessageID string `json:"message_id"`
	TurnID    string `json:"turn_id"`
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
		contract.Op{ID: "session.revert", Method: "POST", Path: "/api/session/{id}/revert", Request: SessionRevertRequest{},
			Response: map[int]any{200: SessionInfo{}}, Errors: []int{400, 404},
			Refine: func(req, _ *jsonschema.Schema) {
				one := 1
				req.Properties["message_id"].MinLength = &one
			}},
		contract.Op{ID: "session.prompt", Method: "POST", Path: "/api/session/{id}/prompt", Request: PromptRequest{},
			Response: map[int]any{202: PromptAccepted{}}, Errors: []int{400, 404, 409},
			Refine: func(req, _ *jsonschema.Schema) {
				one := 1
				req.Properties["text"].MinLength = &one
			}},
		contract.Op{ID: "session.interrupt", Method: "POST", Path: "/api/session/{id}/interrupt",
			Response: map[int]any{204: nil}, Errors: []int{404}},
	)
}

func (c *Core) info(s session.Session) SessionInfo {
	return SessionInfo{Session: s, Busy: c.busy(s.ID)}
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
	items, err := c.d.Store.ListSessions(r.Context(), project)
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
	s, err := c.d.Store.CreateSession(r.Context(), session.CreateSession{
		ProjectID: project, Title: req.Title, Agent: req.Agent, Model: req.Model,
	})
	if err != nil {
		return err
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

// stopTurn aborts the running turn of a session, waits for it to settle and
// forgets the runner.
func (c *Core) stopTurn(id string) {
	rn, found := c.existingRunner(id)
	if !found {
		return
	}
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
	c.stopTurn(id)
	if err := c.d.Store.DeleteSession(r.Context(), id); err != nil {
		return err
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
	s, err := c.d.Store.RevertSession(r.Context(), r.PathValue("id"), req.MessageID)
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
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return invalid("body.text", "too_short")
	}
	cfg := c.cfg()
	name := req.Agent
	if name == "" {
		name = sess.Agent
	}
	ag, err := agent.Resolve(cfg, name)
	if err != nil {
		return err
	}
	pid, mid, err := c.pickModel(req.Model, ag, sess)
	if err != nil {
		return err
	}
	if err := c.checkProvider(pid, mid); err != nil {
		return err
	}
	in := agent.PromptInput{Text: text, Agent: ag, Model: pid + "/" + mid}
	for _, m := range c.models(cfg) {
		if m.ProviderID == pid && m.ID == mid {
			in.ContextLimit, in.OutputLimit = m.Limit.Context, m.Limit.Output
			break
		}
	}
	info, err := c.runner(id).Start(r.Context(), in)
	if err != nil {
		return err
	}
	return ok(w, http.StatusAccepted, PromptAccepted{MessageID: info.MessageID, TurnID: info.TurnID})
}

// pickModel chooses the model of a turn: the request, then the agent, then
// the session, then the configured default.
func (c *Core) pickModel(req *session.ModelRef, ag agent.Agent, sess session.Session) (string, string, error) {
	if req != nil && req.ProviderID != "" && req.ModelID != "" {
		return req.ProviderID, req.ModelID, nil
	}
	if p, m, ok := splitRef(ag.Model); ok {
		return p, m, nil
	}
	if sess.Model != nil && sess.Model.ProviderID != "" && sess.Model.ModelID != "" {
		return sess.Model.ProviderID, sess.Model.ModelID, nil
	}
	if p, m, ok := splitRef(c.cfg().Model); ok {
		return p, m, nil
	}
	return "", "", invalid("body.model", "required")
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
