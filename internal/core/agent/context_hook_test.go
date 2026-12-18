package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// The context hook changes the system blocks and tools of each request; a
// removed tool is not offered and a call to it does not run.
func TestContextHookEditsRequest(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "grep", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}, say("done"))
	hooks := &hook.Runner{}
	hooks.Register(hook.Context, func(_ context.Context, ev *hook.Event) error {
		c := ev.Context
		c.System = append(c.System, "PLUGIN RULES")
		for i := range c.Tools {
			switch c.Tools[i].Name {
			case "read":
				c.Tools[i].Description = "Read narrow ranges."
			case "grep":
				c.Tools[i].Remove = true
			}
		}
		return nil
	})
	tools := &countTools{}
	r, st, _, sid := setup(t, p, func(d *agent.Deps) { d.Tools, d.Hooks = tools, hooks })
	if _, err := r.Submit(context.Background(), ask("go"), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	req := p.Requests()[0]
	if req.System[len(req.System)-1] != "PLUGIN RULES" {
		t.Fatalf("system = %q", req.System)
	}
	if len(req.Tools) != 1 || req.Tools[0].Name != "read" || req.Tools[0].Description != "Read narrow ranges." {
		t.Fatalf("tools = %+v", req.Tools)
	}
	if tools.runs.Load() != 0 {
		t.Fatal("the removed tool ran")
	}
	if d := storedToolPart(t, st, sid, "c1"); d["status"] != "error" || !strings.Contains(d["error"].(string), "unknown tool") {
		t.Fatalf("part = %v", d)
	}
}
