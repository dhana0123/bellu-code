package reasoning

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var inactive = []provider.Effort{provider.EffortNone, provider.EffortOff, "max"}

func TestActive(t *testing.T) {
	for _, e := range []provider.Effort{provider.EffortLow, provider.EffortMedium, provider.EffortHigh} {
		if !Active(e) {
			t.Errorf("Active(%q) = false", e)
		}
	}
	for _, e := range inactive {
		if Active(e) {
			t.Errorf("Active(%q) = true", e)
		}
	}
}

func TestInactiveProducesNothing(t *testing.T) {
	for _, e := range inactive {
		if Anthropic(e, 32000) != nil || OpenAIResponses(e) != nil || Compat(e) != nil ||
			Google(e, 0) != nil || Bedrock("anthropic.claude-sonnet-4-5", e, 32000) != nil {
			t.Errorf("effort %q produced options", e)
		}
	}
}

func budget(t *testing.T, opts map[string]any, outer, key string) int {
	t.Helper()
	m, ok := opts[outer].(map[string]any)
	if !ok {
		t.Fatalf("missing %s in %v", outer, opts)
	}
	return m[key].(int)
}

func TestAnthropic(t *testing.T) {
	cases := []struct {
		e    provider.Effort
		max  int
		want int // 0 means nil
	}{
		{provider.EffortLow, 32000, 2048},
		{provider.EffortMedium, 32000, 8192},
		{provider.EffortHigh, 32000, 24576},
		{provider.EffortHigh, 8192, 8191},
		{provider.EffortLow, 1025, 1024},
		{provider.EffortLow, 1024, 0},
		{provider.EffortHigh, 0, 0},
	}
	for _, c := range cases {
		got := Anthropic(c.e, c.max)
		if c.want == 0 {
			if got != nil {
				t.Errorf("Anthropic(%q,%d) = %v, want nil", c.e, c.max, got)
			}
			continue
		}
		if b := budget(t, got, "thinking", "budget_tokens"); b != c.want {
			t.Errorf("Anthropic(%q,%d) budget = %d, want %d", c.e, c.max, b, c.want)
		}
		if got["thinking"].(map[string]any)["type"] != "enabled" {
			t.Errorf("type not enabled: %v", got)
		}
	}
}

func TestOpenAIAndCompat(t *testing.T) {
	want := map[string]any{"reasoning": map[string]any{"effort": "medium", "summary": "auto"}}
	if got := OpenAIResponses(provider.EffortMedium); !reflect.DeepEqual(got, want) {
		t.Errorf("OpenAIResponses = %v", got)
	}
	if got := Compat(provider.EffortHigh); !reflect.DeepEqual(got, map[string]any{"reasoning_effort": "high"}) {
		t.Errorf("Compat = %v", got)
	}
}

func TestGoogle(t *testing.T) {
	cases := []struct {
		e         provider.Effort
		max, want int
	}{
		{provider.EffortLow, 0, 1024},
		{provider.EffortMedium, 0, 8192},
		{provider.EffortHigh, 0, 24576},
		{provider.EffortHigh, 8192, 8191},
		{provider.EffortLow, 300, 512},
	}
	for _, c := range cases {
		got := Google(c.e, c.max)
		if b := budget(t, got, "thinkingConfig", "thinkingBudget"); b != c.want {
			t.Errorf("Google(%q,%d) = %d, want %d", c.e, c.max, b, c.want)
		}
		if got["thinkingConfig"].(map[string]any)["includeThoughts"] != true {
			t.Errorf("includeThoughts missing: %v", got)
		}
	}
}

func TestBedrock(t *testing.T) {
	for _, m := range []string{"anthropic.claude-sonnet-4-5-20250929-v1:0", "us.anthropic.claude-3-7-sonnet", "arn:aws:bedrock:x/claude-opus-4-1"} {
		if !IsBedrockAnthropic(m) {
			t.Errorf("IsBedrockAnthropic(%q) = false", m)
		}
		if !reflect.DeepEqual(Bedrock(m, provider.EffortLow, 32000), Anthropic(provider.EffortLow, 32000)) {
			t.Errorf("Bedrock(%q) differs from Anthropic", m)
		}
	}
	for _, m := range []string{"amazon.nova-pro-v1:0", "meta.llama3-70b", "openai.gpt-oss-120b"} {
		if IsBedrockAnthropic(m) || Bedrock(m, provider.EffortHigh, 32000) != nil {
			t.Errorf("non-Anthropic %q produced options", m)
		}
	}
}

func TestMerge(t *testing.T) {
	body := map[string]any{"model": "x", "reasoning_effort": "low", "max_tokens": 10}
	if !Merge(body, Compat(provider.EffortHigh)) {
		t.Fatal("Merge returned false")
	}
	want := map[string]any{"model": "x", "reasoning_effort": "high", "max_tokens": 10}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body = %v", body)
	}
	if Merge(body, nil) {
		t.Error("Merge(nil) returned true")
	}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("Merge(nil) changed body: %v", body)
	}
}
