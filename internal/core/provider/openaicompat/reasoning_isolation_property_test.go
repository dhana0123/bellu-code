package openaicompat

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/reasoning"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

// Feature: reasoning-timeline-parity, Property 5: Reasoning touches only reasoning keys
//
// **Validates: Requirements 3.1, 3.10**
func TestPropertyReasoningTouchesOnlyReasoningKeys(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cfgOpts := streamprop.GenOptions(t, "cfg.options")
		p := New(Config{
			Options:  cfgOpts,
			CacheKey: rapid.Bool().Draw(t, "cfg.cacheKey"),
			Gateway:  rapid.Bool().Draw(t, "cfg.gateway"),
		})
		req := streamprop.GenRequest(t, []string{"deepseek-reasoner", "anthropic/claude-sonnet-4.5", "qwen3"})

		build := func(r provider.Request) map[string]any {
			b, _ := p.requestBody(r)
			return b
		}
		base := streamprop.JSONValue(build(req))
		if blank := streamprop.JSONValue(build(streamprop.WithoutBlocks(req))); !reflect.DeepEqual(base, blank) {
			t.Fatalf("Blocks changed a request without effort:\n%v\n%v", base, blank)
		}
		if _, ok := base.(map[string]any)["reasoning_effort"]; ok && !streamprop.HasAny([]string{"reasoning_effort"}, cfgOpts, req.Options) {
			t.Fatalf("reasoning_effort sent without a reasoning_effort option: %v", base)
		}
		off := req
		off.Reasoning = provider.EffortOff
		if got := streamprop.JSONValue(build(off)); !reflect.DeepEqual(base, got) {
			t.Fatalf("effort off changed the body:\n%v\n%v", base, got)
		}

		act := req
		act.Reasoning = streamprop.GenEffort(t, "effort")
		want := map[string]any{"reasoning_effort": reasoning.Compat(act.Reasoning)["reasoning_effort"]}
		streamprop.CheckOnlyKeys(t, base, build(act), want)
	})
}
