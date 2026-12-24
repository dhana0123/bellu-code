package bedrock

import (
	"encoding/json"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

var isolationModels = []string{
	"anthropic.claude-sonnet-4-5-20250929-v1:0",
	"us.anthropic.claude-opus-4-6-v1:0",
	"anthropic.claude-sonnet-5-1-v1:0", // thinking block binding
	"amazon.nova-2-lite-v1:0",
	"meta.llama3-70b-instruct-v1:0",
	"openai.gpt-oss-120b-1:0",
}

// Feature: reasoning-timeline-parity, Property 5: Reasoning touches only reasoning keys
//
// **Validates: Requirements 3.1, 3.10**
func TestPropertyReasoningTouchesOnlyReasoningKeys(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cfgOpts := streamprop.GenOptions(t, "cfg.options")
		p := New(Config{Options: cfgOpts})
		req := streamprop.GenRequest(t, isolationModels)

		// build splits the Converse input into the decoded additional model
		// request fields, where reasoning goes, and everything else.
		build := func(r provider.Request) (extra map[string]any, rest any) {
			in, _, err := p.build(r)
			if err != nil {
				t.Fatal(err)
			}
			extra = map[string]any{}
			if in.AdditionalModelRequestFields != nil {
				raw, err := in.AdditionalModelRequestFields.MarshalSmithyDocument()
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(raw, &extra); err != nil {
					t.Fatal(err)
				}
				in.AdditionalModelRequestFields = nil
			}
			return extra, in
		}
		baseExtra, baseRest := build(req)
		blankExtra, blankRest := build(streamprop.WithoutBlocks(req))
		if !reflect.DeepEqual(baseExtra, blankExtra) || !reflect.DeepEqual(baseRest, blankRest) {
			t.Fatalf("Blocks changed a request without effort:\n%v\n%v", baseExtra, blankExtra)
		}
		// Without an effort, thinking comes only from options and from the
		// model defaults that predate reasoning effort (adaptive thinking
		// with an effort option, block binding on Claude 5.1+).
		if _, ok := baseExtra["thinking"]; ok {
			_, effortOpt := cfgOpts["effort"]
			if _, ok := req.Options["effort"]; ok {
				effortOpt = true
			}
			if !streamprop.HasAny([]string{"thinking"}, cfgOpts, req.Options) &&
				!(effortOpt && supportsAdaptive(req.Model)) && !supportsBinding(req.Model) {
				t.Fatalf("thinking sent without a thinking option: %v", baseExtra)
			}
		}
		off := req
		off.Reasoning = provider.EffortOff
		if offExtra, offRest := build(off); !reflect.DeepEqual(baseExtra, offExtra) || !reflect.DeepEqual(baseRest, offRest) {
			t.Fatalf("effort off changed the input:\n%v\n%v", baseExtra, offExtra)
		}

		// Replay of stored thinking blocks with an active effort is
		// checked by Property 10; here the request carries no Blocks.
		act := streamprop.WithoutBlocks(req)
		act.Reasoning = streamprop.GenEffort(t, "effort")
		actExtra, actRest := build(act)
		// Nova 2 rejects maxTokens at high effort, so that field may go.
		if isNova2(act.Model) && act.Reasoning == provider.EffortHigh {
			noMax := req
			noMax.MaxOut = 0
			_, baseRest = build(noMax)
		}
		if !reflect.DeepEqual(baseRest, actRest) {
			t.Fatalf("effort changed fields outside additionalModelRequestFields")
		}
		// The selected variant writes its fields; thinking goes through
		// thinkingFields and applyBindingDefault.
		maxOut := act.MaxOut
		info := variant.InfoFor(act, variant.PkgBedrock)
		info.OutputLimit = maxOut
		if maxOut <= 0 {
			info.OutputLimit = 32000
		}
		want := map[string]any{}
		if v, ok := variant.Select(info, act.Reasoning); ok {
			vextra, _ := variant.BedrockWire(v)
			for k, val := range vextra {
				want[k] = val
			}
			if vt, has := vextra["thinking"]; has {
				th := applyBindingDefault(act.Model, thinkingFields(vt, maxOut))
				want["thinking"] = th
				want["anthropic_beta"] = nil
				if th["block_binding"] != nil {
					want["anthropic_beta"] = []string{ThinkingBindingBeta}
				}
			}
		}
		streamprop.CheckOnlyKeys(t, baseExtra, actExtra, want)
	})
}
