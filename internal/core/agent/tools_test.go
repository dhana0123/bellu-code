package agent_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

type stubTool struct {
	name string
	runs *atomic.Int32
}

func (s stubTool) Name() string                    { return s.name }
func (s stubTool) Description() string             { return s.name }
func (s stubTool) InputSchema() *jsonschema.Schema { return &jsonschema.Schema{Type: "object"} }
func (s stubTool) Target(json.RawMessage) (tool.Target, error) {
	return tool.Target{Kind: tool.TargetName, Value: s.name}, nil
}
func (s stubTool) Run(context.Context, tool.Call) (tool.Result, error) {
	s.runs.Add(1)
	return tool.Result{Text: "ran " + s.name}, nil
}

func TestWiringDeniedThenRejectedEndsTurn(t *testing.T) {
	runs := &atomic.Int32{}
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "blocked", Arguments: []byte(`{}`)},
		provider.ToolCall{ID: "c2", Name: "asked", Arguments: []byte(`{}`)},
		provider.ToolCall{ID: "c3", Name: "free", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}})
	r, st, bus, sid := setup(t, p)
	pm := permission.New(bus, config.Permissions{
		"blocked": {Action: config.ActionDeny},
		"asked":   {Action: config.ActionAsk},
		"*":       {Action: config.ActionAllow},
	})
	box := agent.NewToolbox(pm,
		stubTool{"blocked", runs}, stubTool{"asked", runs}, stubTool{"free", runs})
	r = agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: sid, Provider: p, Tools: box})
	if _, err := r.Start(context.Background(), agent.PromptInput{Text: "hi", Agent: agent.Agent{Name: "build"}, Model: "fake/m"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(pm.List(sid)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no permission request")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := pm.Reply(pm.List(sid)[0].ID, permission.ReplyReject); err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Calls run in parallel: the free call ran; the denied and the rejected
	// call did not.
	if runs.Load() != 1 {
		t.Fatalf("tools ran %d times, want only the free call", runs.Load())
	}
	msgs, _ := st.Messages(context.Background(), sid)
	got := map[string]string{}
	for _, m := range msgs[1].Parts {
		if m.Type != session.PartTool {
			continue
		}
		var d struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		_ = json.Unmarshal(m.Data, &d)
		got[m.CallID] = d.Status + ":" + d.Error
	}
	if got["c1"] != "error:denied by configuration" || got["c2"] != "error:The user declined this tool call" ||
		got["c3"] != "completed:" {
		t.Fatalf("results = %v", got)
	}
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("requests = %d, the turn should end after the rejection", n)
	}
}
