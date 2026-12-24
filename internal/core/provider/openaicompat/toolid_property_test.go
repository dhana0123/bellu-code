package openaicompat

import (
	"regexp"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

type idCase struct {
	name   string
	cfg    Config
	model  string
	family idFamily
}

var idCases = []idCase{
	{"mistral-flag", Config{ID: "custom", Mistral: true}, "some-model", idFamilyMistral},
	{"mistral-model", Config{ID: "custom"}, "mistral-large-latest", idFamilyMistral},
	{"claude-model", Config{ID: "custom"}, "anthropic/claude-sonnet-4", idFamilyClaude},
	{"openai-provider", Config{ID: "openai"}, "gpt-5", idFamilyOpenAI},
}

// genToolHistory draws a history of user turns and assistant tool calls with
// matching results. It returns the messages and the original ids in call order.
func genToolHistory(t *rapid.T) ([]provider.Message, []string) {
	idGen := rapid.OneOf(
		rapid.String(),
		rapid.StringMatching(`[A-Za-z0-9._:-]{0,60}`),
		rapid.StringN(41, 200, -1),
		rapid.StringMatching(`[a-c.é猫]{1,3}`),
	)
	ids := rapid.SliceOfNDistinct(idGen, 1, 12, rapid.ID[string]).Draw(t, "ids")
	var msgs []provider.Message
	user := func(label string) {
		for i, n := 0, rapid.IntRange(0, 2).Draw(t, label); i < n; i++ {
			msgs = append(msgs, provider.Message{Role: provider.RoleUser, Text: "u"})
		}
	}
	user("users0")
	for len(ids) > 0 {
		n := rapid.IntRange(1, min(3, len(ids))).Draw(t, "calls")
		turn := ids[:n]
		ids = ids[n:]
		am := provider.Message{Role: provider.RoleAssistant}
		for _, id := range turn {
			am.ToolCalls = append(am.ToolCalls, provider.ToolCall{ID: id, Name: "f", Arguments: []byte(`{}`)})
		}
		msgs = append(msgs, am)
		for _, id := range turn {
			msgs = append(msgs, provider.Message{Role: provider.RoleToolResult, ToolCallID: id, Text: "r"})
		}
		user("users")
	}
	var order []string
	for _, m := range msgs {
		for _, tc := range m.ToolCalls {
			order = append(order, tc.ID)
		}
	}
	return msgs, order
}

var (
	mistralIDRe = regexp.MustCompile(`^[A-Za-z0-9]{9}$`)
	claudeIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// Feature: adaptive-model-layer, Property 21: Tool call ids match the family pattern
// **Validates: Requirements 8.1, 8.2, 8.3**
// Feature: adaptive-model-layer, Property 22: Tool call id rewriting is consistent and injective
// **Validates: Requirements 8.4, 8.5**
// Feature: adaptive-model-layer, Property 23: Mistral message order
// **Validates: Requirements 8.6, 8.7**
func TestPropertyToolIDsEndToEnd(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := rapid.SampledFrom(idCases).Draw(t, "case")
		msgs, order := genToolHistory(t)
		p := New(c.cfg)
		body := p.buildBody(provider.Request{Model: c.model, Messages: msgs})
		wire := body["messages"].([]wireMessage)

		var callIDs, resultIDs []string
		for _, m := range wire {
			for _, tc := range m.ToolCalls {
				callIDs = append(callIDs, tc.ID)
			}
			if m.Role == "tool" {
				resultIDs = append(resultIDs, m.ToolCallID)
			}
		}
		if len(callIDs) != len(order) || len(resultIDs) != len(order) {
			t.Fatalf("got %d calls, %d results, want %d", len(callIDs), len(resultIDs), len(order))
		}
		seen := map[string]string{}
		for i, orig := range order {
			id := callIDs[i]
			switch c.family {
			case idFamilyMistral:
				if !mistralIDRe.MatchString(id) {
					t.Fatalf("mistral id %q from %q", id, orig)
				}
			case idFamilyClaude:
				if !claudeIDRe.MatchString(id) {
					t.Fatalf("claude id %q from %q", id, orig)
				}
			case idFamilyOpenAI:
				if len(id) > 40 {
					t.Fatalf("openai id too long (%d) from %q", len(id), orig)
				}
			}
			if resultIDs[i] != id {
				t.Fatalf("call id %q != result id %q for %q", id, resultIDs[i], orig)
			}
			if prev, dup := seen[id]; dup {
				t.Fatalf("originals %q and %q both became %q", prev, orig, id)
			}
			seen[id] = orig
		}

		if c.family == idFamilyMistral {
			for i := 1; i < len(wire); i++ {
				if wire[i-1].Role == "tool" && wire[i].Role == "user" {
					t.Fatalf("tool followed by user at %d", i)
				}
				if wire[i-1].Role == "user" && wire[i].Role == "user" {
					t.Fatalf("adjacent users at %d", i)
				}
			}
		}
	})
}
