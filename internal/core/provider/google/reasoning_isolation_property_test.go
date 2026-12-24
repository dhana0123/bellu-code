package google

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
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

		act := req
		act.Reasoning = streamprop.GenEffort(t, "effort")
		got := build(act)
		want := map[string]any{}
		info := variant.InfoFor(act, variant.PkgGoogle)
		if info.OutputLimit <= 0 {
			info.OutputLimit = defaultOutputLimit
		}
		if v, ok := variant.Select(info, act.Reasoning); ok {
			if tc, ok := variant.GoogleWire(v)["thinkingConfig"]; ok {
				want["generationConfig.thinkingConfig"] = fitThinking(tc, act.MaxOut)
			}
		}
		streamprop.CheckOnlyKeys(t, base, got, want)
	})
}
