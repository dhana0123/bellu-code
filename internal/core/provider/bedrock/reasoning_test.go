package bedrock

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

// extraFields decodes AdditionalModelRequestFields, or nil when unset.
func extraFields(t *testing.T, req provider.Request) (map[string]any, bool) {
	t.Helper()
	in, sent, err := New(Config{}).build(req)
	if err != nil {
		t.Fatal(err)
	}
	if in.AdditionalModelRequestFields == nil {
		return nil, sent
	}
	raw, err := in.AdditionalModelRequestFields.MarshalSmithyDocument()
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	return got, sent
}

func TestReasoningAnthropicBudgets(t *testing.T) {
	const model = "anthropic.claude-sonnet-4-5-v1:0"
	cases := []struct {
		effort provider.Effort
		maxOut int
		want   float64
	}{
		{"high", 32000, 16000},
		{"low", 32000, 16000}, // clamped to the nearest listed effort
		{"high", 4096, 2048},
		{"high", 1025, 1024}, // budget keeps its 1024 floor, below maxTokens
	}
	for _, c := range cases {
		got, sent := extraFields(t, provider.Request{Model: model, MaxOut: c.maxOut, Reasoning: c.effort, Info: budgetInfo(model)})
		th, _ := got["thinking"].(map[string]any)
		if !sent || th["type"] != "enabled" || th["budget_tokens"] != c.want || th["budget_tokens"].(float64) >= float64(c.maxOut) {
			t.Errorf("%s/%d: sent=%v fields=%v, want budget %v", c.effort, c.maxOut, sent, got, c.want)
		}
	}
}

func TestReasoningClaude46Adaptive(t *testing.T) {
	for _, model := range []string{"anthropic.claude-sonnet-4-6-v1:0", "us.anthropic.claude-sonnet-4-6-v1:0"} {
		got, sent := extraFields(t, provider.Request{Model: model, MaxOut: 32000, Reasoning: "high"})
		th, _ := got["thinking"].(map[string]any)
		oc, _ := got["output_config"].(map[string]any)
		if !sent || th["type"] != "adaptive" || th["budget_tokens"] != nil || oc["effort"] != "high" {
			t.Errorf("%s: sent=%v fields=%v", model, sent, got)
		}
	}
}

func TestReasoningClaude45DefaultsToEffort(t *testing.T) {
	got, sent := extraFields(t, provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000, Reasoning: "high"})
	oc, _ := got["output_config"].(map[string]any)
	if !sent || got["thinking"] != nil || oc["effort"] != "high" {
		t.Errorf("fields = %v", got)
	}
}

func TestReasoningNova2(t *testing.T) {
	got, sent := extraFields(t, provider.Request{Model: "amazon.nova-2-lite-v1:0", MaxOut: 32000, Reasoning: "medium"})
	rc, _ := got["reasoningConfig"].(map[string]any)
	if !sent || rc["maxReasoningEffort"] != "medium" || got["thinking"] != nil {
		t.Errorf("fields = %v", got)
	}
	in, _, err := New(Config{}).build(provider.Request{Model: "amazon.nova-2-lite-v1:0", MaxOut: 32000, Reasoning: "high"})
	if err != nil || in.InferenceConfig != nil {
		t.Errorf("high effort kept maxTokens: %v %v", in.InferenceConfig, err)
	}
}

func TestReasoningReplacesUserThinking(t *testing.T) {
	const model = "anthropic.claude-sonnet-4-5-v1:0"
	got, sent := extraFields(t, provider.Request{
		Model: model, MaxOut: 32000, Reasoning: "high", Info: budgetInfo(model),
		Options: map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": 3000}, "topK": 40},
	})
	th, _ := got["thinking"].(map[string]any)
	if !sent || th["budget_tokens"] != float64(16000) || got["top_k"] != float64(40) {
		t.Errorf("fields = %v", got)
	}
}

func TestReasoningCallerOptionsWithoutVariant(t *testing.T) {
	got, sent := extraFields(t, provider.Request{
		Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000,
		Options: map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": 3000}},
	})
	th, _ := got["thinking"].(map[string]any)
	if sent || th["budget_tokens"] != float64(3000) {
		t.Errorf("sent=%v fields=%v", sent, got)
	}
}

func TestReasoningKeepsBindingDefault(t *testing.T) {
	got, sent := extraFields(t, provider.Request{Model: "anthropic.claude-opus-5-1-v1:0", MaxOut: 32000, Reasoning: "low"})
	th, _ := got["thinking"].(map[string]any)
	if !sent || th["type"] != "adaptive" || th["budget_tokens"] != nil || th["block_binding"] == nil || got["anthropic_beta"] == nil {
		t.Errorf("fields = %v", got)
	}
}

func TestReasoningNothingSent(t *testing.T) {
	for name, req := range map[string]provider.Request{
		"off":          {Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000, Reasoning: "off"},
		"empty":        {Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000},
		"no reasoning": {Model: "meta.llama3-70b-instruct-v1:0", MaxOut: 32000, Reasoning: "medium", Info: &provider.ModelInfo{Package: variant.PkgBedrock, ID: "meta.llama3-70b-instruct-v1:0"}},
	} {
		got, sent := extraFields(t, req)
		if sent || got["thinking"] != nil || got["output_config"] != nil || got["reasoningConfig"] != nil {
			t.Errorf("%s: sent=%v fields=%v", name, sent, got)
		}
	}
}

func TestReasoningSentOnError(t *testing.T) {
	req := provider.Request{Model: "anthropic.claude-sonnet-4-6-v1:0", MaxOut: 32000,
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}}
	exc := []ev{{kind: "validationException", payload: `{"message":"bad thinking"}`, err: true}}
	var body map[string]any
	req.Reasoning = "high"
	_, err := collect(t, serve(t, exc, 200, "", nil, &body), req)
	var pe *provider.Error
	if !errors.As(err, &pe) || !pe.ReasoningSent {
		t.Fatalf("with reasoning: err = %#v", err)
	}
	if f, _ := body["additionalModelRequestFields"].(map[string]any); f["thinking"] == nil {
		t.Errorf("wire body lacks thinking: %v", body)
	}
	req.Reasoning = "off"
	_, err = collect(t, serve(t, exc, 200, "", nil, nil), req)
	if !errors.As(err, &pe) || pe.ReasoningSent {
		t.Fatalf("without reasoning: err = %#v", err)
	}
}
