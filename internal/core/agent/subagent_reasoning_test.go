package agent_test

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/modelpick"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// reasoningResolver picks the stored model, else the agent model, and counts
// the models in capable as reasoning capable.
type reasoningResolver struct{ capable map[string]bool }

func (r reasoningResolver) Turn(stored *session.ModelRef, agentModel string) (modelpick.Choice, error) {
	if stored != nil {
		return modelpick.Choice{ProviderID: stored.ProviderID, ModelID: stored.ModelID}, nil
	}
	for i := 0; i < len(agentModel); i++ {
		if agentModel[i] == '/' {
			return modelpick.Choice{ProviderID: agentModel[:i], ModelID: agentModel[i+1:]}, nil
		}
	}
	return modelpick.Choice{ProviderID: "fake", ModelID: "m"}, nil
}
func (reasoningResolver) Limits(string, string) (int, int) { return 0, 0 }
func (reasoningResolver) Prices(string, string) (session.Prices, bool) {
	return session.Prices{}, false
}
func (r reasoningResolver) SupportsReasoning(p, m string) bool { return r.capable[p+"/"+m] }

// childEffort returns the reasoning_effort of the child's first user message.
func childEffort(t *testing.T, st *session.Store, childID string) string {
	t.Helper()
	msgs, err := st.Messages(context.Background(), childID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Message.Role == session.RoleUser {
			return m.Message.ReasoningEffort
		}
	}
	t.Fatalf("child %s has no user message", childID)
	return ""
}

func TestSubagentEffortFromParentScope(t *testing.T) {
	cases := []struct {
		name       string
		agentModel string // "" inherits the parent's fake/m
		capable    map[string]bool
		parent     provider.Effort
		want       string
	}{
		{"same model passes parent effort", "", map[string]bool{"fake/m": true}, provider.EffortHigh, "high"},
		{"same model passes off", "", map[string]bool{"fake/m": true}, provider.EffortOff, "off"},
		{"different capable model gets medium", "fake/other", map[string]bool{"fake/m": true, "fake/other": true}, provider.EffortHigh, "medium"},
		{"different non-capable model gets none", "fake/other", map[string]bool{"fake/m": true}, provider.EffortHigh, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
			h, st, parentID := subagentHost(t, p)
			h.Models = reasoningResolver{capable: tc.capable}
			h.Config = func() config.Config {
				return config.Config{Agents: map[string]config.Agent{"helper": {Mode: agent.ModeSubagent, Model: tc.agentModel}}}
			}
			ctx := agent.WithCallScope(context.Background(), agent.CallScope{
				SessionID: parentID, Model: "fake/m", Reasoning: tc.parent,
			})
			res, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "go"})
			if err != nil {
				t.Fatal(err)
			}
			if got := childEffort(t, st, res.SessionID); got != tc.want {
				t.Fatalf("child effort %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSubagentEffortWithoutResolver(t *testing.T) {
	// No resolver: the same model still passes the parent effort; another
	// model counts as not capable.
	p := fake.New(fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}},
		fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
	h, st, parentID := subagentHost(t, p)
	ctx := agent.WithCallScope(context.Background(), agent.CallScope{Model: "fake/m", Reasoning: provider.EffortLow})
	res, err := h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if got := childEffort(t, st, res.SessionID); got != "low" {
		t.Fatalf("same model effort %q, want low", got)
	}
	res, err = h.RunSubagent(ctx, tool.SubagentRequest{ParentSessionID: parentID, Agent: "helper", Prompt: "b", Model: "fake/x"})
	if err != nil {
		t.Fatal(err)
	}
	if got := childEffort(t, st, res.SessionID); got != "" {
		t.Fatalf("other model effort %q, want none", got)
	}
}
