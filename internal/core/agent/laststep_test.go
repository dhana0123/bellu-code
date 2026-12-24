package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// lastStepRequests runs a two-step turn (step limit 2) on model and returns
// the requests of both steps.
func lastStepRequests(t *testing.T, model string, info *provider.ModelInfo) []provider.Request {
	t.Helper()
	p := fake.New(toolStep(), say("done"))
	r, _, _, _ := setup(t, p, func(d *agent.Deps) { d.Tools = &scopeTools{} })
	in := effortPrompt(provider.EffortHigh, true)
	in.Model = model
	in.Agent.Steps = 2
	in.Resolve = func() (agent.ResolvedModel, error) {
		return agent.ResolvedModel{Model: model, Reasoning: true, Info: info}, nil
	}
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	return reqs
}

// Req 14.1: an Anthropic model keeps its tools on the last step but is sent
// without reasoning, because the wrap-up message is an assistant prefill.
func TestLastStepAnthropicThinking(t *testing.T) {
	reqs := lastStepRequests(t, "anthropic/claude-sonnet-4-5", nil)
	if reqs[0].Reasoning != provider.EffortHigh || reqs[1].Reasoning != "" {
		t.Fatalf("efforts = %q, %q", reqs[0].Reasoning, reqs[1].Reasoning)
	}
	last := reqs[1]
	if tail := last.Messages[len(last.Messages)-1]; tail.Role != provider.RoleAssistant || tail.Text != agent.TextWrapUp {
		t.Fatalf("tail = %+v", tail)
	}
	if !strings.HasPrefix(agent.TextWrapUp, "This is your last step: tools won't run.") {
		t.Fatalf("wrap-up text = %q", agent.TextWrapUp)
	}
}

// Req 14.2: an OpenAI-compatible model keeps the turn's reasoning and the
// tool list on the last step.
func TestLastStepOpenAICompatibleKeepsReasoning(t *testing.T) {
	reqs := lastStepRequests(t, "groq/llama", &provider.ModelInfo{Family: "openai-compatible"})
	if reqs[1].Reasoning != provider.EffortHigh {
		t.Fatalf("last step reasoning = %q, want high", reqs[1].Reasoning)
	}
	if len(reqs[1].Tools) != len(reqs[0].Tools) {
		t.Fatalf("tools %d vs %d", len(reqs[1].Tools), len(reqs[0].Tools))
	}
}

// Req 14.3: a tool call on the last step is an error result; the tool does
// not run.
func TestLastStepToolCallIsError(t *testing.T) {
	p := fake.New(call("c1"), call("c2"))
	tools := &countTools{}
	r, st, _, sid := setup(t, p, func(d *agent.Deps) { d.Tools = tools })
	in := ask("go")
	in.Agent.Steps = 2
	if _, err := r.Submit(context.Background(), in, ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if n := int(tools.runs.Load()); n != 1 {
		t.Fatalf("tool runs = %d, want 1", n)
	}
	if d := storedToolPart(t, st, sid, "c2"); d["status"] != "error" {
		t.Fatalf("part = %v", d)
	}
}

// The turn passes the family of the resolved model to the prompt, so the
// kimi rule sees it.
func TestTurnPromptUsesModelFamily(t *testing.T) {
	b, err := agent.Resolve(config.Config{}, agent.Build)
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(say("ok"))
	r, _, _, _ := setup(t, p)
	in := ask("go")
	in.Agent = b
	in.Model = "x/k3"
	in.Resolve = func() (agent.ResolvedModel, error) {
		return agent.ResolvedModel{Model: "x/k3", Info: &provider.ModelInfo{Family: "kimi"}}, nil
	}
	if _, err := r.Submit(context.Background(), in, ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	want := agent.PromptForModel(b, "x", "k3", "", "kimi")
	if want == agent.PromptFor(b, "x", "k3") {
		t.Fatal("kimi rule has no effect")
	}
	got := strings.Join(p.Requests()[0].System, "\n")
	if !strings.Contains(got, want) {
		t.Fatalf("system lacks the kimi prompt")
	}
}
