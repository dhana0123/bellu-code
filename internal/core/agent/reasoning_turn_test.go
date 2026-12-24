package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// scopeTools records the CallScope of every call.
type scopeTools struct {
	mu     sync.Mutex
	scopes []agent.CallScope
}

func (*scopeTools) Specs() []provider.ToolSpec { return []provider.ToolSpec{{Name: "read"}} }
func (s *scopeTools) Run(ctx context.Context, c provider.ToolCall, _ func(map[string]any)) (agent.ToolOutput, error) {
	s.mu.Lock()
	s.scopes = append(s.scopes, agent.ScopeFrom(ctx))
	s.mu.Unlock()
	return agent.ToolOutput{Text: "ok"}, nil
}

// effortPrompt is a prompt on a model whose capability is capable.
func effortPrompt(e provider.Effort, capable bool) agent.PromptInput {
	in := prompt()
	in.Reasoning = e
	in.Resolve = func() (agent.ResolvedModel, error) {
		return agent.ResolvedModel{Model: "fake/m", Reasoning: capable}, nil
	}
	return in
}

func efforts(p *fake.Provider) []provider.Effort {
	var out []provider.Effort
	for _, r := range p.Requests() {
		out = append(out, r.Reasoning)
	}
	return out
}

func toolStep() fake.Turn {
	return fake.Turn{Parts: []provider.Part{
		provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls},
	}}
}

func noticeParts(t *testing.T, st *session.Store, sid string) []map[string]string {
	t.Helper()
	msgs, err := st.Messages(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]string
	for _, m := range msgs {
		for _, p := range m.Parts {
			if p.Type == session.PartNotice {
				var d map[string]string
				_ = json.Unmarshal(p.Data, &d)
				out = append(out, d)
			}
		}
	}
	return out
}

// Every step of a turn carries the prompt's effort; it is stored on the
// user message and reaches the tool calls' scope (Req 2.6, 3.1).
func TestTurnSendsEffortOnEveryStep(t *testing.T) {
	p := fake.New(toolStep(), say("done"))
	tools := &scopeTools{}
	r, st, _, sid := setup(t, p, func(d *agent.Deps) { d.Tools = tools })
	if _, err := r.Start(context.Background(), effortPrompt(provider.EffortHigh, true)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := efforts(p); len(got) != 2 || got[0] != provider.EffortHigh || got[1] != provider.EffortHigh {
		t.Fatalf("efforts = %v", got)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	if msgs[0].Message.ReasoningEffort != "high" {
		t.Fatalf("user effort = %q", msgs[0].Message.ReasoningEffort)
	}
	if len(tools.scopes) != 1 || tools.scopes[0].Model != "fake/m" || tools.scopes[0].Reasoning != provider.EffortHigh {
		t.Fatalf("scopes = %+v", tools.scopes)
	}
}

// A model that is not reasoning capable gets no reasoning (Req 3.1).
func TestTurnNotCapableSendsNoReasoning(t *testing.T) {
	p := fake.New(say("done"))
	r, _, _, _ := setup(t, p)
	if _, err := r.Start(context.Background(), effortPrompt(provider.EffortHigh, false)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := efforts(p); len(got) != 1 || got[0] != provider.EffortNone {
		t.Fatalf("efforts = %v", got)
	}
}

// A resume without an effort reuses the one recorded on the user message
// (Req 2.7).
func TestResumeUsesRecordedEffort(t *testing.T) {
	p := fake.New(say("one"), say("two"))
	r, _, _, _ := setup(t, p)
	if _, err := r.Start(context.Background(), effortPrompt(provider.EffortLow, true)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if _, err := r.Resume(context.Background(), effortPrompt(provider.EffortNone, true)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := efforts(p); len(got) != 2 || got[1] != provider.EffortLow {
		t.Fatalf("efforts = %v", got)
	}
}

// A rejected reasoning request is redone once without reasoning, records
// one notice, keeps reasoning off for the turn and the next turn uses the
// recorded effort again (Req 4.1, 4.3, 4.4).
func TestReasoningFallback(t *testing.T) {
	long := strings.Repeat("é", 600)
	p := fake.New(fake.RejectsReasoning(long), toolStep(), say("done"), say("next"))
	r, st, _, sid := setup(t, p)
	if _, err := r.Start(context.Background(), effortPrompt(provider.EffortHigh, true)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	want := []provider.Effort{provider.EffortHigh, "", ""}
	if got := efforts(p); len(got) != 3 || got[0] != want[0] || got[1] != "" || got[2] != "" {
		t.Fatalf("efforts = %v", got)
	}
	notes := noticeParts(t, st, sid)
	if len(notes) != 1 || notes[0]["kind"] != "reasoning_off" ||
		notes[0]["text"] != "Reasoning was turned off for this turn: "+strings.Repeat("é", 500) {
		t.Fatalf("notices = %v", notes)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	rejected := msgs[1].Message
	if rejected.Outcome != session.OutcomeCompleted || len(rejected.Error) != 0 {
		t.Fatalf("rejected attempt = %+v", rejected)
	}
	for _, part := range msgs[1].Parts {
		if part.Type == session.PartFinish {
			t.Fatal("rejected attempt has a finish part")
		}
	}
	if last := msgs[len(msgs)-1].Message; last.Outcome != session.OutcomeCompleted {
		t.Fatalf("turn outcome = %q", last.Outcome)
	}
	if _, err := r.Start(context.Background(), effortPrompt(provider.EffortHigh, true)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := efforts(p); len(got) != 4 || got[3] != provider.EffortHigh {
		t.Fatalf("second turn efforts = %v", got)
	}
}

// A failed redo fails the turn with its own error and keeps the notice
// (Req 4.5).
func TestReasoningFallbackRedoFails(t *testing.T) {
	p := fake.New(fake.RejectsReasoning("no thinking"), fake.Failed(provider.KindInvalidRequest, "still bad", false))
	r, st, _, sid := setup(t, p)
	if _, err := r.Start(context.Background(), effortPrompt(provider.EffortMedium, true)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := efforts(p); len(got) != 2 || got[1] != "" {
		t.Fatalf("efforts = %v", got)
	}
	if n := len(noticeParts(t, st, sid)); n != 1 {
		t.Fatalf("notices = %d", n)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	last := msgs[len(msgs)-1].Message
	if last.Outcome != session.OutcomeFailed || !strings.Contains(string(last.Error), "still bad") {
		t.Fatalf("last = %+v", last)
	}
}

// No redo after output, without ReasoningSent, or for another kind
// (Req 4.2).
func TestReasoningFallbackNotApplied(t *testing.T) {
	for name, turn := range map[string]fake.Turn{
		"output":   fake.Failed(provider.KindInvalidRequest, "x", true, provider.TextDelta{Text: "a"}),
		"not sent": fake.Failed(provider.KindInvalidRequest, "x", false),
		"kind":     fake.Failed(provider.KindAuth, "x", true),
	} {
		t.Run(name, func(t *testing.T) {
			p := fake.New(turn)
			r, st, _, sid := setup(t, p)
			if _, err := r.Start(context.Background(), effortPrompt(provider.EffortHigh, true)); err != nil {
				t.Fatal(err)
			}
			waitIdle(t, r)
			if got := efforts(p); len(got) != 1 {
				t.Fatalf("efforts = %v", got)
			}
			if n := len(noticeParts(t, st, sid)); n != 0 {
				t.Fatalf("notices = %d", n)
			}
		})
	}
}

// ResolvedModel.Info reaches the provider request.
func TestTurnCarriesModelInfoToRequest(t *testing.T) {
	p := fake.New(say("done"))
	r, _, _, _ := setup(t, p)
	info := &provider.ModelInfo{ProviderID: "fake", ID: "m", Family: "f", ContextLimit: 100, Reasoning: true}
	in := prompt()
	in.Resolve = func() (agent.ResolvedModel, error) {
		return agent.ResolvedModel{Model: "fake/m", Info: info}, nil
	}
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	reqs := p.Requests()
	if len(reqs) != 1 || reqs[0].Info != info {
		t.Fatalf("requests = %+v", reqs)
	}
}
