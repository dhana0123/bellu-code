package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/codemode"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/schedule"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// ScheduleCreateRequest is the body of POST /api/schedule.
type ScheduleCreateRequest struct {
	SessionID string                     `json:"session_id" jsonschema:"Session the prompt is sent to"`
	Name      string                     `json:"name,omitempty" jsonschema:"Short label"`
	When      session.ScheduleWhen       `json:"when,omitzero" jsonschema:"When it fires; optional with until"`
	Ends      *session.ScheduleEnds      `json:"ends,omitempty"`
	If        *session.ScheduleCondition `json:"if,omitempty" jsonschema:"Checked on every slot; the prompt is sent each time it passes"`
	Until     *session.ScheduleCondition `json:"until,omitempty" jsonschema:"Polled; the prompt is sent once when it passes. Defaults to every 30 seconds for 24 hours"`
	Prompt    string                     `json:"prompt" jsonschema:"The message the session receives when the schedule fires"`
}

// ScheduleListQuery filters GET /api/schedule.
type ScheduleListQuery struct {
	SessionID string `json:"session_id" jsonschema:"Session whose schedules are listed"`
}

func init() {
	declare(
		contract.Op{ID: "schedule.create", Method: "POST", Path: "/api/schedule", Request: ScheduleCreateRequest{},
			Response: map[int]any{201: session.Schedule{}}, Errors: []int{400, 404, 409}},
		contract.Op{ID: "schedule.list", Method: "GET", Path: "/api/schedule", Query: ScheduleListQuery{},
			Response: map[int]any{200: DataList[session.Schedule]{}}, Errors: []int{400, 404}},
		contract.Op{ID: "schedule.get", Method: "GET", Path: "/api/schedule/{id}",
			Response: map[int]any{200: session.Schedule{}}, Errors: []int{404}},
		contract.Op{ID: "schedule.pause", Method: "POST", Path: "/api/schedule/{id}/pause",
			Response: map[int]any{200: session.Schedule{}}, Errors: []int{404, 409}},
		contract.Op{ID: "schedule.resume", Method: "POST", Path: "/api/schedule/{id}/resume",
			Response: map[int]any{200: session.Schedule{}}, Errors: []int{404, 409}},
		contract.Op{ID: "schedule.delete", Method: "DELETE", Path: "/api/schedule/{id}",
			Response: map[int]any{204: nil}, Errors: []int{404}},
	)
}

var _ tool.ScheduleHost = (*Core)(nil)

func scheduleError(err error) error {
	if errors.Is(err, schedule.ErrInvalid) {
		return &ValidationError{Message: err.Error(), Fields: []FieldError{{Path: "body", Reason: "invalid"}}}
	}
	return err
}

// CreateSchedule validates in and stores it as a schedule of sessionID.
func (c *Core) CreateSchedule(ctx context.Context, sessionID string, in session.Schedule) (session.Schedule, error) {
	if _, err := c.d.Store.GetSession(ctx, sessionID); err != nil {
		return session.Schedule{}, err
	}
	existing, err := c.d.Store.ListSchedules(ctx, sessionID)
	if err != nil {
		return session.Schedule{}, err
	}
	open := 0
	for _, s := range existing {
		if s.Status != session.ScheduleDone {
			open++
		}
	}
	if open >= schedule.MaxPerSession {
		return session.Schedule{}, &codedError{code: CodeConflict,
			message: fmt.Sprintf("a session may have at most %d schedules that are not done", schedule.MaxPerSession)}
	}
	sess, err := c.d.Store.GetSession(ctx, sessionID)
	if err != nil {
		return session.Schedule{}, err
	}
	now := time.Now()
	plan, err := schedule.Plan(in, now)
	if err != nil {
		return session.Schedule{}, scheduleError(err)
	}
	plan.SessionID = sessionID
	if cond, until := schedule.Condition(plan); cond != nil {
		if plan.Approved, err = c.approveCheck(ctx, sess, cond); err != nil {
			return session.Schedule{}, err
		}
		// The first check runs now: it sets the starting state, shows a
		// broken check at once, and fires an until schedule that already
		// passes at its first slot.
		res, err := c.CheckSchedule(ctx, plan)
		if err != nil {
			return session.Schedule{}, &ValidationError{Message: err.Error(), Fields: []FieldError{{Path: "body.condition", Reason: "invalid"}}}
		}
		plan.CheckState, plan.LastOutput, plan.CheckCount = res.State, res.Output, 1
		if until && res.Wake {
			ms := now.UnixMilli()
			plan.NextDue = &ms
		}
	}
	sc, err := c.d.Store.CreateSchedule(ctx, plan)
	if err == nil && c.d.ScheduleWake != nil {
		c.d.ScheduleWake()
	}
	return sc, err
}

// ListSchedules returns the schedules of a session.
func (c *Core) ListSchedules(ctx context.Context, sessionID string) ([]session.Schedule, error) {
	if _, err := c.d.Store.GetSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return c.d.Store.ListSchedules(ctx, sessionID)
}

// scheduleOf returns schedule id when it belongs to sessionID ("" skips the check).
func (c *Core) scheduleOf(ctx context.Context, sessionID, id string) (session.Schedule, error) {
	sc, err := c.d.Store.GetSchedule(ctx, id)
	if err != nil {
		return sc, err
	}
	if sessionID != "" && sc.SessionID != sessionID {
		return session.Schedule{}, session.ErrNotFound
	}
	return sc, nil
}

// SetScheduleActive pauses or resumes a schedule.
func (c *Core) SetScheduleActive(ctx context.Context, sessionID, id string, active bool) (session.Schedule, error) {
	sc, err := c.scheduleOf(ctx, sessionID, id)
	if err != nil {
		return sc, err
	}
	switch {
	case sc.Status == session.ScheduleDone:
		return sc, &codedError{code: CodeConflict, message: "the schedule is done"}
	case active && sc.Status == session.SchedulePaused:
		sc = schedule.Resumed(sc, time.Now())
	case !active && sc.Status == session.ScheduleActive:
		sc.Status = session.SchedulePaused
	default:
		return sc, nil
	}
	out, err := c.d.Store.SaveSchedule(ctx, sc)
	if err == nil && c.d.ScheduleWake != nil {
		c.d.ScheduleWake()
	}
	return out, err
}

// DeleteSchedule removes a schedule of the session.
func (c *Core) DeleteSchedule(ctx context.Context, sessionID, id string) error {
	if _, err := c.scheduleOf(ctx, sessionID, id); err != nil {
		return err
	}
	return c.d.Store.DeleteSchedule(ctx, id)
}

// FireSchedule sends a schedule's prompt to its session as a queued
// prompt: it starts a turn when the session is idle, else the next one.
func (c *Core) FireSchedule(ctx context.Context, sc session.Schedule) error {
	return c.submit(ctx, sc.SessionID, sc.Prompt, nil, session.DeliveryQueue)
}

// submit adds a prompt to a session's Inbox with the session's agent.
// submit stores a runtime prompt: a scheduled prompt, or with notice set a
// synthetic one. It reuses the latest effort recorded in the session (Req
// 2.7); with none recorded the runner resolves it.
func (c *Core) submit(ctx context.Context, id, text string, notice *session.Notice, delivery string) error {
	sess, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return err
	}
	cfg := c.cfg()
	ag, err := agent.Resolve(cfg, sess.Agent)
	if err != nil {
		if ag, err = agent.Resolve(cfg, session.DefaultAgent); err != nil {
			return err
		}
	}
	latest, err := c.d.Store.LatestReasoningEffort(ctx, id)
	if err != nil {
		return err
	}
	effort, _ := provider.ParseEffort(latest)
	in := agent.PromptInput{Text: text, Agent: ag, Synthetic: notice != nil, Notice: notice, Reasoning: effort,
		Resolve: agent.TurnResolve(c.resolver(), c.d.Store, id, ag.Model)}
	_, err = c.runner(id).Submit(ctx, in, delivery)
	return err
}

func (c *Core) scheduleCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[ScheduleCreateRequest](r)
	if err != nil {
		return err
	}
	sc, err := c.CreateSchedule(r.Context(), req.SessionID, session.Schedule{Name: req.Name, When: req.When, Ends: req.Ends,
		If: req.If, Until: req.Until, Prompt: req.Prompt})
	if err != nil {
		return err
	}
	return ok(w, http.StatusCreated, sc)
}

func (c *Core) scheduleList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[ScheduleListQuery](r)
	if err != nil {
		return err
	}
	if q.SessionID == "" {
		return invalid("query.session_id", "required")
	}
	items, err := c.ListSchedules(r.Context(), q.SessionID)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, list(items))
}

func (c *Core) scheduleGet(w http.ResponseWriter, r *http.Request) error {
	sc, err := c.scheduleOf(r.Context(), "", r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, sc)
}

func (c *Core) schedulePause(w http.ResponseWriter, r *http.Request) error {
	sc, err := c.SetScheduleActive(r.Context(), "", r.PathValue("id"), false)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, sc)
}

func (c *Core) scheduleResume(w http.ResponseWriter, r *http.Request) error {
	sc, err := c.SetScheduleActive(r.Context(), "", r.PathValue("id"), true)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, sc)
}

func (c *Core) scheduleDelete(w http.ResponseWriter, r *http.Request) error {
	if err := c.DeleteSchedule(r.Context(), "", r.PathValue("id")); err != nil {
		return err
	}
	return noContent(w)
}

// approveCheck makes sure the condition may run unattended. A schedule the
// agent makes (the context carries its call scope) asks, through the
// normal permission flow, for the shell command or for each tool a code
// check names. One the user makes through the API is approved by them;
// deny rules still apply. It returns the approved tool permission keys.
func (c *Core) approveCheck(ctx context.Context, sess session.Session, cond *session.ScheduleCondition) ([]string, error) {
	scope := agent.ScopeFrom(ctx)
	byAgent := scope.SessionID != ""
	decide := func(chk permission.Check) error {
		if c.d.Permissions == nil {
			return &codedError{code: CodeConflict, message: "permissions are not available"}
		}
		chk.SessionID, chk.ProjectID, chk.Agent = sess.ID, sess.ProjectID, scope.Permissions
		chk.NoAsk = !byAgent
		v := c.d.Permissions.CheckVerdict(ctx, chk)
		if v.Decision == permission.Allowed || (v.Unasked && !byAgent) {
			return nil
		}
		what := chk.Tool
		if chk.Command {
			what = "the check command"
		}
		return &codedError{code: CodeConflict, message: what + " was not approved to run unattended"}
	}
	if strings.TrimSpace(cond.Run) != "" {
		return nil, decide(permission.Check{Tool: "shell", Command: true, Target: cond.Run})
	}
	names, err := schedule.CodeTools(cond.Code)
	if err != nil {
		return nil, scheduleError(err)
	}
	var keys []string
	for _, name := range names {
		t := c.lookupTool(name)
		if t == nil {
			return nil, &ValidationError{Message: "the check calls tool " + name + ", which is not on offer",
				Fields: []FieldError{{Path: "body.condition.code", Reason: "unknown_tool"}}}
		}
		key := tool.PermissionKey(t)
		if err := decide(permission.Check{Tool: key, Save: []string{"*"}}); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// lookupTool finds a tool of the session runners' Toolbox by name.
func (c *Core) lookupTool(name string) tool.Tool {
	box, ok := c.d.Runner.Tools.(*agent.Toolbox)
	if !ok || box == nil {
		return nil
	}
	var all []tool.Tool
	if box.Source != nil {
		all = append(all, box.Source()...)
	}
	if box.Wrapped != nil {
		all = append(all, box.Wrapped()...)
	}
	for _, t := range all {
		if t.Name() == name {
			return t
		}
	}
	return nil
}

// CheckSchedule runs the condition of sc in its session's folder. Shell
// checks run there directly; deny rules for the command still stop them.
// Code checks call tools through the Toolbox unattended: a call the rules
// would ask about runs only when its tool was approved with the schedule.
func (c *Core) CheckSchedule(ctx context.Context, sc session.Schedule) (schedule.CheckResult, error) {
	cond, _ := schedule.Condition(sc)
	if cond == nil {
		return schedule.CheckResult{Wake: true}, nil
	}
	sess, err := c.d.Store.GetSession(ctx, sc.SessionID)
	if err != nil {
		return schedule.CheckResult{}, err
	}
	dir := c.d.ProjectDir
	if sess.Directory != "" {
		dir = sess.Directory
	}
	if strings.TrimSpace(cond.Run) != "" {
		if c.d.Permissions != nil {
			v := c.d.Permissions.CheckVerdict(ctx, permission.Check{SessionID: sess.ID, ProjectID: sess.ProjectID,
				Tool: "shell", Command: true, Target: cond.Run, NoAsk: true})
			if v.Decision == permission.Denied {
				return schedule.CheckResult{}, errors.New("the rules deny the check command")
			}
		}
		return schedule.ShellCheck(ctx, dir, cond, sc.CheckState)
	}
	names, err := schedule.CodeTools(cond.Code)
	if err != nil {
		return schedule.CheckResult{}, err
	}
	scope := agent.CallScope{SessionID: sess.ID, ProjectID: sess.ProjectID, Directory: sess.Directory,
		Unattended: true, Approved: sc.Approved}
	n := 0
	caller := codemode.CallerFunc(func(cctx context.Context, name string, input json.RawMessage) (string, bool, error) {
		if c.d.Runner.Tools == nil {
			return "tools are not available", true, nil
		}
		n++
		out, err := c.d.Runner.Tools.Run(agent.WithCallScope(cctx, scope),
			provider.ToolCall{ID: fmt.Sprintf("%s.check.%d", sc.ID, n), Name: name, Arguments: input}, nil)
		switch {
		case errors.Is(err, agent.ErrDenied):
			return "permission denied for " + name, true, nil
		case errors.Is(err, agent.ErrRejected):
			return name + " needs approval and no one is there to give it", true, nil
		case err != nil:
			return err.Error(), true, nil
		}
		return out.Text, false, nil
	})
	return schedule.CodeCheck(ctx, cond, sc.CheckState, sc.CheckCount, time.Now(), names, caller)
}
