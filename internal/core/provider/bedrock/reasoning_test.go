package bedrock

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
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
	cases := []struct {
		effort provider.Effort
		maxOut int
		want   float64
	}{
		{"low", 32000, 2048},
		{"medium", 32000, 8192},
		{"high", 32000, 24576},
		{"high", 4096, 4095}, // clamped below max_tokens
		{"low", 1025, 1024},
	}
	for _, c := range cases {
		got, sent := extraFields(t, provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: c.maxOut, Reasoning: c.effort})
		th, _ := got["thinking"].(map[string]any)
		if !sent || th["type"] != "enabled" || th["budget_tokens"] != c.want {
			t.Errorf("%s/%d: sent=%v fields=%v, want budget %v", c.effort, c.maxOut, sent, got, c.want)
		}
	}
}

func TestReasoningReplacesUserThinking(t *testing.T) {
	got, sent := extraFields(t, provider.Request{
		Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000, Reasoning: "medium",
		Options: map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": 3000}, "topK": 40},
	})
	th, _ := got["thinking"].(map[string]any)
	if !sent || th["budget_tokens"] != float64(8192) || got["top_k"] != float64(40) {
		t.Errorf("fields = %v", got)
	}
}

func TestReasoningKeepsBindingDefault(t *testing.T) {
	got, sent := extraFields(t, provider.Request{Model: "anthropic.claude-opus-5-1-v1:0", MaxOut: 32000, Reasoning: "low"})
	th, _ := got["thinking"].(map[string]any)
	if !sent || th["type"] != "enabled" || th["budget_tokens"] != float64(2048) || th["block_binding"] == nil || got["anthropic_beta"] == nil {
		t.Errorf("fields = %v", got)
	}
}

func TestReasoningNothingSent(t *testing.T) {
	for name, req := range map[string]provider.Request{
		"off":           {Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000, Reasoning: "off"},
		"empty":         {Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000},
		"small max":     {Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 1024, Reasoning: "high"},
		"no max":        {Model: "anthropic.claude-sonnet-4-5-v1:0", Reasoning: "high"},
		"non-anthropic": {Model: "amazon.nova-pro-v1:0", MaxOut: 32000, Reasoning: "high"},
		"meta":          {Model: "meta.llama3-70b-instruct-v1:0", MaxOut: 32000, Reasoning: "medium"},
	} {
		got, sent := extraFields(t, req)
		if sent || got["thinking"] != nil {
			t.Errorf("%s: sent=%v fields=%v", name, sent, got)
		}
	}
}

func TestReasoningSentOnError(t *testing.T) {
	req := provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0", MaxOut: 32000,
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
