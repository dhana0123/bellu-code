package anthropic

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
		req := streamprop.GenRequest(t, []string{"claude-sonnet-4-5", "claude-opus-4-6"})

		base := streamprop.JSONValue(p.buildBody(req))
		if blank := streamprop.JSONValue(p.buildBody(streamprop.WithoutBlocks(req))); !reflect.DeepEqual(base, blank) {
			t.Fatalf("Blocks changed a request without effort:\n%v\n%v", base, blank)
		}
		if _, ok := base.(map[string]any)["thinking"]; ok && !streamprop.HasAny([]string{"thinking"}, cfgOpts, req.Options) {
			t.Fatalf("thinking sent without a thinking option: %v", base)
		}
		off := req
		off.Reasoning = provider.EffortOff
		if got := streamprop.JSONValue(p.buildBody(off)); !reflect.DeepEqual(base, got) {
			t.Fatalf("effort off changed the body:\n%v\n%v", base, got)
		}

		// Replay of stored thinking blocks with an active effort is
		// checked by Property 10; here the request carries no Blocks.
		act := streamprop.WithoutBlocks(req)
		act.Reasoning = streamprop.GenEffort(t, "effort")
		want := map[string]any{}
		if opts := reasoning.Anthropic(act.Reasoning, maxTokensOf(act)); opts != nil {
			want["thinking"] = opts["thinking"]
		}
		// An effort the mapper leaves out (max_tokens <= 1024) changes nothing.
		streamprop.CheckOnlyKeys(t, base, p.buildBody(act), want)
	})
}
