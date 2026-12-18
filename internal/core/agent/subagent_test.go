package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

func subagentHost(t *testing.T, p provider.Provider) (*agent.SubagentHost, *session.Store, string) {
	t.Helper()
	ctx := context.Background()
	db, err := session.Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
		t.Fatal(err)
	}
	st := session.NewStore(db, event.New())
	parent, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1",
		Model: &session.ModelRef{ProviderID: "fake", ModelID: "m"}})
	if err != nil {
		t.Fatal(err)
	}
	h := &agent.SubagentHost{
		Store: st, Provider: p,
		Config: func() config.Config {
			return config.Config{Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent, Description: "helps"}}}
		},
	}
	return h, st, parent.ID
}

func children(t *testing.T, st *session.Store, parentID string) []session.Session {
	t.Helper()
	list, err := st.ListSessions(context.Background(), "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	var out []session.Session
	for _, s := range list {
		if s.ParentID == parentID {
			out = append(out, s)
		}
	}
	return out
}

func childPrompts(t *testing.T, st *session.Store, sid string) []string {
	t.Helper()
	texts, _ := storedUsers(t, st, sid)
	return texts
}

func TestSubagentToolReturnsChildFinalText(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "child answer"}}})
	h, st, parentID := subagentHost(t, p)
	sub := tool.NewSubagent(h)
	in, _ := json.Marshal(map[string]string{"agent": "helper", "description": "do it", "prompt": "go"})
	var progressed []map[string]any
	res, err := tool.Invoke(context.Background(), sub, tool.Call{ID: "c1", SessionID: parentID, Input: in,
		Progress: func(m map[string]any) { progressed = append(progressed, m) }})
	if err != nil || res.IsError || !strings.HasPrefix(res.Text, "child answer") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	childID, _ := res.Metadata["session_id"].(string)
	child, err := st.GetSession(context.Background(), childID)
	if err != nil || child.ParentID != parentID || child.Agent != "helper" {
		t.Fatalf("child=%+v err=%v", child, err)
	}
	// The child id is published before the child finishes.
	if len(progressed) != 1 || progressed[0]["session_id"] != childID || progressed[0]["agent"] != "helper" {
		t.Fatalf("progress %v", progressed)
	}
	if !strings.Contains(res.Text, "session_id: "+childID) {
		t.Fatalf("result must name the child for follow-ups: %q", res.Text)
	}
	// The child inherits the parent's model; the first prompt says it is a subagent.
	if child.Model == nil || child.Model.ProviderID != "fake" || child.Model.ModelID != "m" {
		t.Fatalf("child model %+v", child.Model)
	}
	if u := childPrompts(t, st, childID); len(u) != 1 || !strings.HasSuffix(u[0], "\n\ngo") || !strings.Contains(u[0], "subagent") {
		t.Fatalf("child prompt %q", u)
	}
	bad, _ := json.Marshal(map[string]string{"agent": "nope", "prompt": "go"})
	if res, _ := tool.Invoke(context.Background(), sub, tool.Call{SessionID: parentID, Input: bad}); !res.IsError || !strings.Contains(res.Text, `Unknown agent "nope"`) {
		t.Fatalf("unknown agent must be an error result: %+v", res)
	}
}

func TestSubagentModelOrder(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
	h, st, parentID := subagentHost(t, p)
	h.Config = func() config.Config {
		return config.Config{Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent, Model: "fake/agent"}}}
	}
	ctx := context.Background()
	res, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := st.GetSession(ctx, res.SessionID); c.Model == nil || c.Model.ModelID != "agent" {
		t.Fatalf("agent model not stored: %+v", c.Model)
	}
	res, err = h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "b", Model: "fake/call"})
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := st.GetSession(ctx, res.SessionID); c.Model == nil || c.Model.ModelID != "call" {
		t.Fatalf("call model not stored: %+v", c.Model)
	}
	if _, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "c", Model: "nomodel"}); !isRefusal(err) {
		t.Fatalf("bad model: %v", err)
	}
}

func isRefusal(err error) bool {
	var r tool.Refusal
	return errors.As(err, &r)
}

func TestSubagentRefusesPrimaryAgent(t *testing.T) {
	h, st, parentID := subagentHost(t, fake.New())
	_, err := h.RunSubagent(context.Background(), tool.SubagentRequest{ParentSessionID: parentID, Agent: agent.Build, Prompt: "go"})
	if !isRefusal(err) || err.Error() != "Agent build cannot run as a subagent" {
		t.Fatalf("err = %v", err)
	}
	if len(children(t, st, parentID)) != 0 {
		t.Fatal("no child may be created")
	}
}

func TestSubagentDepthLimit(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
	h, st, parentID := subagentHost(t, p)
	ctx := context.Background()
	res, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := agent.Depth(ctx, st, res.SessionID); d != 1 {
		t.Fatalf("depth = %d", d)
	}
	// Default limit 1: the child may not start a subagent.
	_, err = h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: res.SessionID, Agent: "helper", Prompt: "b"})
	if !isRefusal(err) || !strings.Contains(err.Error(), "depth limit is 1") || !strings.Contains(err.Error(), "runtime.subagent_depth") {
		t.Fatalf("err = %v", err)
	}
	if len(children(t, st, res.SessionID)) != 0 {
		t.Fatal("no grandchild may be created")
	}
	two, zero := 2, 0
	h.Config = func() config.Config {
		return config.Config{Runtime: &config.Runtime{SubagentDepth: &two},
			Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent}}}
	}
	if _, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: res.SessionID, Agent: "helper", Prompt: "b"}); err != nil {
		t.Fatalf("depth 2: %v", err)
	}
	h.Config = func() config.Config {
		return config.Config{Runtime: &config.Runtime{SubagentDepth: &zero},
			Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent}}}
	}
	if _, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "c"}); !isRefusal(err) || !strings.Contains(err.Error(), "runtime.subagent_depth") {
		t.Fatalf("depth 0: %v", err)
	}
}

func TestSubagentFollowUp(t *testing.T) {
	p := fake.New(
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "first"}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "second"}}},
	)
	h, st, parentID := subagentHost(t, p)
	ctx := context.Background()
	res, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "a"})
	if err != nil || res.Text != "first" {
		t.Fatalf("%+v %v", res, err)
	}
	var progressed map[string]any
	again, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "more",
		SessionID: res.SessionID, Progress: func(m map[string]any) { progressed = m }})
	if err != nil || again.SessionID != res.SessionID || again.Text != "second" {
		t.Fatalf("%+v %v", again, err)
	}
	if progressed["session_id"] != res.SessionID {
		t.Fatalf("progress %v", progressed)
	}
	if n := len(children(t, st, parentID)); n != 1 {
		t.Fatalf("%d children, want 1", n)
	}
	if u := childPrompts(t, st, res.SessionID); len(u) != 2 || u[1] != "more" {
		t.Fatalf("child prompts %q", u)
	}
	// A session that is not a child of the caller is refused, and nothing is created.
	for _, id := range []string{parentID, "ses_missing"} {
		_, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "x", SessionID: id})
		if !isRefusal(err) || !strings.Contains(err.Error(), "is not a subagent session") {
			t.Fatalf("%s: err = %v", id, err)
		}
	}
	other, _ := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1"})
	if _, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: other.ID, Agent: "helper", Prompt: "x", SessionID: res.SessionID}); !isRefusal(err) {
		t.Fatalf("foreign child: err = %v", err)
	}
	if n := len(children(t, st, parentID)); n != 1 {
		t.Fatalf("%d children after refusals", n)
	}
}

func TestSubagentToolParentAbortStopsChild(t *testing.T) {
	bp := blockingProvider{started: make(chan struct{}, 1)}
	h, st, parentID := subagentHost(t, bp)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "go"})
		done <- err
	}()
	<-bp.started
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error after abort")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child did not stop")
	}
	for _, s := range children(t, st, parentID) {
		msgs, _ := st.Messages(context.Background(), s.ID)
		if len(msgs) < 2 || msgs[1].Message.Outcome != session.OutcomeAborted {
			t.Fatalf("child not aborted: %+v", msgs)
		}
	}
}

func TestSubagentPermissionKeyTargetAndSave(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
	h, _, parentID := subagentHost(t, p)
	pm := permission.New(nil, nil)
	box := agent.NewToolbox(pm, tool.NewSubagent(h))
	ctx := agent.WithCallScope(context.Background(), agent.CallScope{SessionID: parentID, ProjectID: "prj_1"})
	args := []byte(`{"agent":"helper","prompt":"go"}`)
	done := make(chan error, 1)
	go func() {
		_, err := box.Run(ctx, provider.ToolCall{ID: "c", Name: "subagent", Arguments: args}, nil)
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(pm.List(parentID)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no permission request")
		}
		time.Sleep(5 * time.Millisecond)
	}
	req := pm.List(parentID)[0]
	if req.Tool != "subagent" || req.Target != "helper" || len(req.Save) != 1 || req.Save[0] != "helper" {
		t.Fatalf("request %+v", req)
	}
	if err := pm.Reply(req.ID, permission.ReplyAllowAlways); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// A config rule under the old name applies to the subagent tool.
	pm.SetGlobal(config.Permissions{"task": {Action: config.ActionDeny}})
	if _, err := box.Run(ctx, provider.ToolCall{ID: "d", Name: "subagent", Arguments: []byte(`{"agent":"other","prompt":"go"}`)}, nil); !errors.Is(err, agent.ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied", err)
	}
}
