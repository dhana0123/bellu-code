package agent_test

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// The wrap-up step at the agent's step limit of a non-Anthropic model keeps
// the effort (Req 14.2); the Anthropic exception is in laststep_test.go.
func TestWrapUpStepKeepsReasoning(t *testing.T) {
	p := fake.New(toolStep(), toolStep(), say("never"))
	tools := &scopeTools{}
	r, _, _, _ := setup(t, p, func(d *agent.Deps) { d.Tools = tools })
	in := effortPrompt(provider.EffortHigh, true)
	in.Agent.Steps = 2
	if _, err := r.Start(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	got := efforts(p)
	if len(got) != 2 || got[0] != provider.EffortHigh || got[1] != provider.EffortHigh {
		t.Fatalf("efforts = %v, want [high high]", got)
	}
	if last := p.Requests()[1]; last.ToolChoice != provider.ToolChoiceNone {
		t.Fatalf("step 2 is not the wrap-up step: tool choice %q", last.ToolChoice)
	}
}

// A step that fails while a reasoning block is open still sets time_end on
// it (Req 4.7).
func TestErrorDuringReasoningSetsTimeEnd(t *testing.T) {
	p := fake.New(fake.Failed(provider.KindAuth, "boom", false, provider.ReasoningDelta{Text: "thinking"}))
	r, st, _, sid := setup(t, p)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	_, data := reasoningParts(t, st, sid)
	if len(data) != 1 || data[0].Text != "thinking" || data[0].Start == nil || data[0].End == nil || *data[0].End < *data[0].Start {
		t.Fatalf("reasoning parts = %+v", data)
	}
	msgs, _ := st.Messages(context.Background(), sid)
	if last := msgs[len(msgs)-1].Message; last.Outcome != session.OutcomeFailed {
		t.Fatalf("outcome = %q, want failed", last.Outcome)
	}
}

// A turn that completes with a reasoning block still open (no
// ReasoningEnd) sets time_end on it (Req 4.7).
func TestCompletionClosesOpenReasoning(t *testing.T) {
	p := fake.New(fake.Turn{Parts: []provider.Part{
		provider.ReasoningDelta{Text: "thinking"},
		provider.TextDelta{Text: "done"},
		provider.Finish{Reason: provider.FinishStop},
	}})
	r, st, _, sid := setup(t, p)
	if _, err := r.Start(context.Background(), prompt()); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	_, data := reasoningParts(t, st, sid)
	if len(data) != 1 || data[0].End == nil || data[0].Start == nil || *data[0].End < *data[0].Start {
		t.Fatalf("reasoning parts = %+v", data)
	}
}
