package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// countIssues is a tool that answers {"count": n} and counts its runs.
type countIssues struct{ runs atomic.Int32 }

func (*countIssues) Name() string                    { return "issues" }
func (*countIssues) Description() string             { return "count issues" }
func (*countIssues) InputSchema() *jsonschema.Schema { return &jsonschema.Schema{Type: "object"} }
func (*countIssues) Target(json.RawMessage) (tool.Target, error) {
	return tool.Target{Kind: tool.TargetName, Value: "issues"}, nil
}
func (c *countIssues) Run(context.Context, tool.Call) (tool.Result, error) {
	n := c.runs.Add(1)
	return tool.Result{Text: `{"count": ` + string(rune('0'+n)) + `}`}, nil
}

func TestScheduleConditionsFromTheAPI(t *testing.T) {
	e := newEnv(t)
	root := t.TempDir()
	e.core.d.ProjectDir = root
	// The rules ask for everything: a user-made schedule is approved by its
	// author, and its tool calls run unattended.
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAsk}})
	e.core.d.Permissions = pm
	issues := &countIssues{}
	e.core.d.Runner.Tools = agent.NewToolbox(pm, issues)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))

	// A shell until check that already passes fires at its first slot.
	if err := os.WriteFile(filepath.Join(root, "done.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := e.do("POST", "/api/schedule", `{"session_id":"`+s.ID+`","until":{"run":"cat done.txt","is":"ok"},"prompt":"ci finished"}`)
	if rec.Code != 201 {
		t.Fatalf("create until: %d %s", rec.Code, rec.Body)
	}
	u := decode[session.Schedule](t, rec)
	if u.When.Every != "30 seconds" || u.CheckCount != 1 || u.NextDue == nil || *u.NextDue > time.Now().UnixMilli() || u.LastOutput != "ok" {
		t.Fatalf("until = %+v", u)
	}

	// A code check calls its tool unattended, approved with the schedule.
	body := `{"session_id":"` + s.ID + `","when":{"every":"1 hour"},"if":{"code":"const r = await tools.issues({}); return {wake: state !== null && r.count > state.n, state: {n: r.count}, message: 'now ' + r.count}"},"prompt":"triage"}`
	rec = e.do("POST", "/api/schedule", body)
	if rec.Code != 201 {
		t.Fatalf("create if: %d %s", rec.Code, rec.Body)
	}
	c := decode[session.Schedule](t, rec)
	if string(c.CheckState) != `{"n":1}` || len(c.Approved) != 1 || c.Approved[0] != "issues" {
		t.Fatalf("code schedule = %+v", c)
	}
	res, err := e.core.CheckSchedule(context.Background(), c)
	if err != nil || !res.Wake || res.Message != "now 2" || issues.runs.Load() != 2 {
		t.Fatalf("check = %+v %v (runs %d)", res, err, issues.runs.Load())
	}
	if len(pm.List("")) != 0 {
		t.Fatal("an unattended check asked the user")
	}

	// Broken checks are refused at creation.
	for _, bad := range []string{
		`{"session_id":"` + s.ID + `","when":{"every":"1h"},"if":{"code":"await tools.nope({})"},"prompt":"x"}`,
		`{"session_id":"` + s.ID + `","when":{"every":"1h"},"if":{"code":"return 5"},"prompt":"x"}`,
		`{"session_id":"` + s.ID + `","when":{"every":"1h"},"if":{"run":"exit 4","is":"x"},"prompt":"x"}`,
	} {
		if rec := e.do("POST", "/api/schedule", bad); rec.Code != 400 {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}
}

func TestAgentMadeConditionNeedsApproval(t *testing.T) {
	e := newEnv(t)
	e.core.d.ProjectDir = t.TempDir()
	pm := permission.New(nil, config.Permissions{"*": {Action: config.ActionAsk}, "shell": {Patterns: []config.PatternRule{{Pattern: "rm *", Action: config.ActionDeny}}}})
	e.core.d.Permissions = pm
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{"model":{"provider_id":"fake","model_id":"m"}}`))
	ctx := agent.WithCallScope(context.Background(), agent.CallScope{SessionID: s.ID, ProjectID: "prj_1", Agent: "build"})
	create := func(cond string) error {
		_, err := e.core.CreateSchedule(ctx, s.ID, session.Schedule{Prompt: "x", When: session.ScheduleWhen{Every: "1 hour"},
			If: &session.ScheduleCondition{Run: cond}})
		return err
	}
	// The user is asked for the command; a reject refuses the schedule.
	done := make(chan error, 1)
	go func() { done <- create("git status --short") }()
	waitPending := func() permission.Request {
		deadline := time.Now().Add(5 * time.Second)
		for len(pm.List(s.ID)) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("no question")
			}
			time.Sleep(5 * time.Millisecond)
		}
		return pm.List(s.ID)[0]
	}
	req := waitPending()
	if req.Tool != "shell" || req.Target != "git status --short" {
		t.Fatalf("asked %+v", req)
	}
	_ = pm.Reply(req.ID, permission.ReplyReject)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "not approved") {
		t.Fatalf("rejected: %v", err)
	}
	go func() { done <- create("git status --short") }()
	_ = pm.Reply(waitPending().ID, permission.ReplyAllowOnce)
	if err := <-done; err != nil {
		t.Fatalf("approved: %v", err)
	}
	// Deny rules refuse without asking.
	if err := create("rm -rf build"); err == nil {
		t.Fatal("denied command accepted")
	}
}
