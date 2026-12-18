package agent_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// countTools runs "read" calls and counts them.
type countTools struct{ runs atomic.Int32 }

func (*countTools) Specs() []provider.ToolSpec {
	return []provider.ToolSpec{{Name: "read"}, {Name: "grep"}}
}

func (c *countTools) Run(_ context.Context, call provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	c.runs.Add(1)
	return agent.ToolOutput{Text: "ok:" + call.ID}, nil
}

// storedToolPart returns the stored data of the tool part with call id id.
func storedToolPart(t *testing.T, st *session.Store, sid, id string) map[string]any {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		for _, p := range m.Parts {
			if p.Type == session.PartTool && p.CallID == id {
				var d map[string]any
				if err := json.Unmarshal(p.Data, &d); err != nil {
					t.Fatal(err)
				}
				return d
			}
		}
	}
	t.Fatalf("no tool part for call %s", id)
	return nil
}

func TestStepLimitWrapUpStep(t *testing.T) {
	ctx := context.Background()
	p := fake.New(call("c1"), call("c2"), say("never"))
	tools := &countTools{}
	r, st, bus, sid := setup(t, p, func(d *agent.Deps) { d.Tools = tools })
	in := ask("go")
	in.Agent.Steps = 2
	if _, err := r.Submit(ctx, in, ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)

	// The step that reaches the limit is the last request of the turn,
	// even though its answer calls a tool.
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	first, last := reqs[0], reqs[1]
	if first.ToolChoice != provider.ToolChoiceAuto {
		t.Fatalf("step 1 tool choice = %q", first.ToolChoice)
	}
	for _, m := range first.Messages {
		if m.Text == agent.TextWrapUp {
			t.Fatal("step 1 carries the wrap-up text")
		}
	}
	if last.ToolChoice != provider.ToolChoiceNone {
		t.Fatalf("wrap-up tool choice = %q, want none", last.ToolChoice)
	}
	if len(last.Tools) == 0 || !reflect.DeepEqual(last.Tools, first.Tools) {
		t.Fatalf("wrap-up tools = %+v, want %+v", last.Tools, first.Tools)
	}
	tail := last.Messages[len(last.Messages)-1]
	if tail.Role != provider.RoleAssistant || tail.Text != agent.TextWrapUp {
		t.Fatalf("wrap-up last message = %+v", tail)
	}
	// Both steps carry the default cache plan keyed by the session, and the
	// request-only wrap-up message is the one that gets the last-message mark.
	for i, r := range reqs {
		if r.Cache != (provider.CachePlan{Key: sid}) {
			t.Fatalf("step %d cache = %+v", i+1, r.Cache)
		}
	}
	if m := last.Cache.Marks(len(last.Tools), len(last.System), len(last.Messages)); !reflect.DeepEqual(m.Messages, []int{len(last.Messages) - 1}) {
		t.Fatalf("wrap-up message marks = %v", m.Messages)
	}

	// The call in the wrap-up answer is not run and gets the error result.
	if n := tools.runs.Load(); n != 1 {
		t.Fatalf("tool runs = %d, want 1", n)
	}
	if d := storedToolPart(t, st, sid, "c2"); d["status"] != "error" || d["error"] != "tools are off after the step limit" {
		t.Fatalf("c2 part = %v", d)
	}
	if d := storedToolPart(t, st, sid, "c1"); d["status"] != "completed" {
		t.Fatalf("c1 part = %v", d)
	}

	// The wrap-up text is request only.
	msgs, err := st.Messages(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		for _, part := range m.Parts {
			if strings.Contains(string(part.Data), "step limit is reached") {
				t.Fatalf("wrap-up text stored in %s", m.Message.ID)
			}
		}
	}
	if n := count(bus, event.TypeSessionError); n != 0 {
		t.Fatalf("session.error = %d", n)
	}
}

func TestStepLimitOneWrapsUpFirstStep(t *testing.T) {
	p := fake.New(say("summary"))
	r, _, _, _ := setup(t, p, func(d *agent.Deps) { d.Tools = &countTools{} })
	in := ask("go")
	in.Agent.Steps = 1
	if _, err := r.Submit(context.Background(), in, ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 1 || reqs[0].ToolChoice != provider.ToolChoiceNone {
		t.Fatalf("requests = %+v", reqs)
	}
}

func TestNoStepLimitNeverWrapsUp(t *testing.T) {
	p := fake.New(call("c1"), call("c2"), call("c3"), say("done"))
	tools := &countTools{}
	r, _, _, _ := setup(t, p, func(d *agent.Deps) { d.Tools = tools })
	if _, err := r.Submit(context.Background(), ask("go"), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 4 || tools.runs.Load() != 3 {
		t.Fatalf("requests = %d, runs = %d", len(reqs), tools.runs.Load())
	}
	for i, req := range reqs {
		if req.ToolChoice != provider.ToolChoiceAuto {
			t.Fatalf("request %d tool choice = %q", i+1, req.ToolChoice)
		}
	}
}

// Only seek has a step limit: it plans, retrieves and answers.
func TestBuiltinAgentsHaveNoStepLimit(t *testing.T) {
	for name, a := range agent.Agents(config.Config{}) {
		want := 0
		if name == agent.Seek {
			want = 4
		}
		if a.Builtin && a.Steps != want {
			t.Fatalf("built-in agent %s has step limit %d, want %d", name, a.Steps, want)
		}
	}
}

// A child shares its parent's cache key and a fork its source's; a "cache"
// option of "none" turns caching off and is not sent on.
func TestCachePlanAffinityAndOption(t *testing.T) {
	ctx := context.Background()
	_, st, bus, sid := setup(t, fake.New())
	child, err := st.CreateSession(ctx, session.CreateSession{ProjectID: "prj_1", ParentID: sid})
	if err != nil {
		t.Fatal(err)
	}
	fork, err := st.ForkSession(ctx, sid, "")
	if err != nil {
		t.Fatal(err)
	}
	run := func(id string, in agent.PromptInput) provider.Request {
		t.Helper()
		p := fake.New(say("ok"))
		r := agent.NewRunner(agent.Deps{Store: st, Bus: bus, SessionID: id, Provider: p})
		if _, err := r.Submit(ctx, in, ""); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, r)
		return p.Requests()[0]
	}
	if got := run(child.ID, ask("hi")).Cache.Key; got != sid {
		t.Fatalf("child key = %q, want parent %q", got, sid)
	}
	if got := run(fork.ID, ask("hi")).Cache.Key; got != sid {
		t.Fatalf("fork key = %q, want source %q", got, sid)
	}
	in := ask("hi")
	in.Option = map[string]any{"cache": "none", "temperature": 0.2}
	req := run(sid, in)
	if !req.Cache.Off || req.Cache.Key != sid {
		t.Fatalf("cache = %+v, want off", req.Cache)
	}
	if _, ok := req.Options["cache"]; ok || req.Options["temperature"] != 0.2 {
		t.Fatalf("options = %v", req.Options)
	}
}

// Each step's request ends its system blocks with the instruction entries:
// the environment of Deps.Environment and the date of Deps.Now.
func TestStepSendsEnvironmentAndDate(t *testing.T) {
	ctx := context.Background()
	p := fake.New(say("ok"))
	day := time.Date(2025, 3, 4, 10, 0, 0, 0, time.UTC)
	env := agent.Environment{Dir: "/w", Root: "/w", Git: true, Platform: "linux"}
	r, _, _, _ := setup(t, p, func(d *agent.Deps) {
		d.Environment = func() agent.Environment { return env }
		d.Now = func() time.Time { return day }
	})
	if _, err := r.Submit(ctx, ask("hi"), ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	sys := reqs[0].System
	want := agent.RenderEntries([]agent.InstructionEntry{env.Entry(), agent.DateEntry(day)})
	if len(sys) == 0 || sys[len(sys)-1] != want {
		t.Fatalf("system = %q, want last %q", sys, want)
	}
}
