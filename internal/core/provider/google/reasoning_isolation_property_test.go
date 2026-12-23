package google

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
		p := New(Config{Options: cfgOpts})
		req := streamprop.GenRequest(t, []string{"gemini-2.5-pro", "gemini-3-pro-preview", "gemini-2.5-flash"})

		build := func(r provider.Request) map[string]any {
			b, _ := p.buildBodyReasoning(r)
			return b
		}
		base := streamprop.JSONValue(build(req))
		if blank := streamprop.JSONValue(build(streamprop.WithoutBlocks(req))); !reflect.DeepEqual(base, blank) {
			t.Fatalf("Blocks changed a request without effort:\n%v\n%v", base, blank)
		}
		// The thinkingConfig option is sent inside generationConfig.
		gen, _ := base.(map[string]any)["generationConfig"].(map[string]any)
		if _, ok := gen["thinkingConfig"]; ok && !streamprop.HasAny([]string{"thinkingConfig"}, cfgOpts, req.Options) {
			t.Fatalf("thinkingConfig sent without a thinkingConfig option: %v", base)
		}
		off := req
		off.Reasoning = provider.EffortOff
		if got := streamprop.JSONValue(build(off)); !reflect.DeepEqual(base, got) {
			t.Fatalf("effort off changed the body:\n%v\n%v", base, got)
		}

		act := req
		act.Reasoning = streamprop.GenEffort(t, "effort")
		want := map[string]any{"generationConfig.thinkingConfig": reasoning.Google(act.Reasoning, act.MaxOut)["thinkingConfig"]}
		streamprop.CheckOnlyKeys(t, base, build(act), want)
	})
}
