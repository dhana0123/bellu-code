package anthropic

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// max_tokens is req.MaxOut rather than the 32000 fallback, and the thinking
// budget fits below it (Req 6.9).
func TestBuildBodyUsesMaxOutAndFitsThinking(t *testing.T) {
	b := New(Config{}).buildBody(provider.Request{Model: "claude-sonnet-4-5", MaxOut: 8192, Reasoning: provider.EffortHigh})
	if b["max_tokens"] != 8192 {
		t.Fatalf("max_tokens = %v", b["max_tokens"])
	}
	budget, ok := thinkingOf(t, b)["budget_tokens"].(int)
	if !ok || budget <= 0 || budget >= 8192 {
		t.Fatalf("budget_tokens = %v", thinkingOf(t, b)["budget_tokens"])
	}
}
