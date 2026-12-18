package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeRunner struct {
	req SubagentRequest
	res SubagentResult
	err error
}

func (f *fakeRunner) Subagents() []SubagentInfo {
	return []SubagentInfo{{Name: "explore", Description: "reads code"}, {Name: "review"}}
}

func (f *fakeRunner) RunSubagent(_ context.Context, req SubagentRequest) (SubagentResult, error) {
	f.req = req
	if req.Progress != nil && f.res.SessionID != "" {
		req.Progress(map[string]any{"session_id": f.res.SessionID, "agent": req.Agent})
	}
	return f.res, f.err
}

func TestSubagentTool(t *testing.T) {
	r := &fakeRunner{res: SubagentResult{SessionID: "child", Text: "found it"}}
	tk := NewSubagent(r)
	if tk.Name() != "subagent" || PermissionKey(tk) != "subagent" {
		t.Fatalf("name %q key %q", tk.Name(), PermissionKey(tk))
	}
	if d := tk.Description(); !strings.Contains(d, "- explore: reads code") || !strings.Contains(d, "- review\n") || !strings.Contains(d, "session_id") {
		t.Fatalf("description %q", d)
	}
	b, _ := json.Marshal(map[string]any{"agent": "explore", "description": "look", "prompt": "find x", "model": "p/m", "session_id": "ses_c"})
	var progressed map[string]any
	res, err := Invoke(context.Background(), tk, Call{ID: "call1", SessionID: "parent", Input: b,
		Progress: func(m map[string]any) { progressed = m }})
	if err != nil || res.IsError || res.Text != "found it\n\nsession_id: child" || res.Metadata["session_id"] != "child" || res.Metadata["agent"] != "explore" {
		t.Fatalf("%+v %v", res, err)
	}
	if progressed["session_id"] != "child" {
		t.Fatalf("progress %v", progressed)
	}
	if q := r.req; q.ParentSessionID != "parent" || q.Agent != "explore" || q.Prompt != "find x" ||
		q.Model != "p/m" || q.SessionID != "ses_c" || q.CallID != "call1" {
		t.Fatalf("request %+v", q)
	}
	tg, _ := tk.Target(b)
	if tg.Kind != TargetName || tg.Value != "explore" {
		t.Fatalf("target %+v", tg)
	}

	r.err = Refusal("Agent build cannot run as a subagent")
	r.res = SubagentResult{}
	res = ftRun(t, tk, map[string]any{"agent": "build", "prompt": "p"})
	if !res.IsError || res.Text != "Agent build cannot run as a subagent" || res.Metadata != nil {
		t.Fatalf("refusal: %+v", res)
	}

	r.err = nil
	r.res = SubagentResult{SessionID: "child", Text: "  "}
	res = ftRun(t, tk, map[string]any{"agent": "explore", "prompt": "p"})
	if res.IsError || !strings.HasPrefix(res.Text, "(the subagent returned no text)") {
		t.Fatalf("empty: %+v", res)
	}

	r.err = errors.New("boom")
	res = ftRun(t, tk, map[string]any{"agent": "explore", "prompt": "p"})
	if !res.IsError || res.Text != "subagent explore failed: boom" || res.Metadata["session_id"] != "child" {
		t.Fatalf("failure: %+v", res)
	}

	res = ftRun(t, NewSubagent(nil), map[string]any{"agent": "explore", "prompt": "p"})
	if !res.IsError || res.Text != "subagents are not available" {
		t.Fatalf("nil runner: %+v", res)
	}
}

func TestSubagentToolCancelledContext(t *testing.T) {
	r := &fakeRunner{err: context.Canceled}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Invoke(ctx, NewSubagent(r), Call{Input: json.RawMessage(`{"agent":"explore","prompt":"p"}`)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}
