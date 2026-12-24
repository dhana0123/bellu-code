package openai

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

// Feature: reasoning-timeline-parity, Property 5: Reasoning touches only reasoning keys
//
// **Validates: Requirements 3.1, 3.10**
func TestPropertyReasoningTouchesOnlyReasoningKeys(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cfgOpts := streamprop.GenOptions(t, "cfg.options")
		p := New(Config{Options: cfgOpts})
		req := streamprop.GenRequest(t, []string{"gpt-5", "o4-mini"})

		build := func(r provider.Request) map[string]any {
			b, _ := p.body(r)
			return b
		}
		base := streamprop.JSONValue(build(req))
		if blank := streamprop.JSONValue(build(streamprop.WithoutBlocks(req))); !reflect.DeepEqual(base, blank) {
			t.Fatalf("Blocks changed a request without effort:\n%v\n%v", base, blank)
		}
		// reasoning_effort and reasoning_summary fold into "reasoning".
		keys := []string{"reasoning", "reasoning_effort", "reasoning_summary"}
		if _, ok := base.(map[string]any)["reasoning"]; ok && !streamprop.HasAny(keys, cfgOpts, req.Options) {
			t.Fatalf("reasoning sent without a reasoning option: %v", base)
		}
		// Any effort, off included, may change only the reasoning key.
		for _, e := range []provider.Effort{provider.EffortOff, streamprop.GenEffort(t, "effort")} {
			act := req
			act.Reasoning = e
			got := build(act)
			streamprop.CheckOnlyKeys(t, base, got, map[string]any{"reasoning": got["reasoning"]})
		}
	})
}
