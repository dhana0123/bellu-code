package anthropic

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Feature: adaptive-model-layer, Property 17: Output limit is written to the declared field
//
// **Validates: Requirements 6.6, 6.7, 6.8**
func TestPropertyAnthropicOutputLimit(t *testing.T) {
	efforts := []provider.Effort{provider.EffortNone, provider.EffortOff, provider.EffortMinimal,
		provider.EffortLow, provider.EffortMedium, provider.EffortHigh, provider.EffortXHigh, provider.EffortMax}
	rapid.Check(t, func(t *rapid.T) {
		maxOut := rapid.OneOf(rapid.Just(0), rapid.IntRange(1, 300000)).Draw(t, "maxOut")
		req := provider.Request{
			Model:     rapid.SampledFrom([]string{"claude-sonnet-4-5", "claude-opus-4-1", "claude-haiku-4-5"}).Draw(t, "model"),
			MaxOut:    maxOut,
			Reasoning: rapid.SampledFrom(efforts).Draw(t, "effort"),
		}
		b := New(Config{}).buildBody(req)
		want := maxOut
		if want == 0 {
			want = 32000
		}
		if b["max_tokens"] != want {
			t.Fatalf("max_tokens = %v, want %d", b["max_tokens"], want)
		}
		if th, ok := b["thinking"].(map[string]any); ok {
			if budget, has := th["budget_tokens"]; has {
				n, _ := budget.(int)
				if n < 1024 || n >= want {
					t.Fatalf("budget_tokens = %v outside [1024, %d)", budget, want)
				}
			}
		}
	})
}
