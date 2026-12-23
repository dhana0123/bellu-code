package reasoning

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

var activeEfforts = []provider.Effort{provider.EffortLow, provider.EffortMedium, provider.EffortHigh}

// genEffort draws the four valid efforts, the empty effort and a few
// near-miss values that must be treated as inactive.
func genEffort() *rapid.Generator[provider.Effort] {
	return rapid.SampledFrom([]provider.Effort{
		provider.EffortNone, provider.EffortOff,
		provider.EffortLow, provider.EffortMedium, provider.EffortHigh,
		"LOW", "High", "max", " medium",
	})
}

// genLimit draws token limits in [lo, 200000] with extra weight on the
// clamping boundaries (1, 1024, 1025, budgets ±1).
func genLimit(lo int) *rapid.Generator[int] {
	edges := []int{}
	for _, v := range []int{0, 1, 2, 511, 512, 513, 1023, 1024, 1025, 2047, 2048, 2049, 8191, 8192, 8193, 24575, 24576, 24577, 200000} {
		if v >= lo {
			edges = append(edges, v)
		}
	}
	return rapid.OneOf(rapid.SampledFrom(edges), rapid.IntRange(lo, 200000))
}

var anthropicModels = []string{
	"anthropic.claude-3-5-sonnet-20240620-v1:0",
	"us.anthropic.claude-sonnet-4-5-20250929-v1:0",
	"anthropic.claude-opus-4-1-20250805-v1:0",
	"ANTHROPIC.CLAUDE-3-HAIKU-20240307-V1:0",
	"claude-sonnet-4-5",
	"eu.claude-opus-4-1",
	"arn:aws:bedrock:us-east-1::foundation-model/anthropic.claude-3-7-sonnet-20250219-v1:0",
}

var otherModels = []string{
	"amazon.nova-pro-v1:0",
	"meta.llama3-70b-instruct-v1:0",
	"mistral.mistral-large-2407-v1:0",
	"cohere.command-r-plus-v1:0",
	"deepseek.r1-v1:0",
	"ai21.jamba-1-5-large-v1:0",
	"",
}

// Feature: reasoning-timeline-parity, Property 4: Per-provider reasoning mapping
//
// **Validates: Requirements 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9, 3.11**
func TestPropertyPerProviderReasoningMapping(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		e := genEffort().Draw(t, "effort")
		m := genLimit(1).Draw(t, "maxTokens")
		o := genLimit(0).Draw(t, "maxOut")
		isAnth := rapid.Bool().Draw(t, "anthropicModel")
		var model string
		if isAnth {
			model = rapid.SampledFrom(anthropicModels).Draw(t, "model")
		} else {
			model = rapid.SampledFrom(otherModels).Draw(t, "model")
		}

		active := e == provider.EffortLow || e == provider.EffortMedium || e == provider.EffortHigh
		if Active(e) != active {
			t.Fatalf("Active(%q) = %v, want %v", e, Active(e), active)
		}

		// Req 3.2: inactive efforts produce nothing in every family.
		if !active {
			for name, got := range map[string]map[string]any{
				"Anthropic":       Anthropic(e, m),
				"OpenAIResponses": OpenAIResponses(e),
				"Compat":          Compat(e),
				"Google":          Google(e, o),
				"Bedrock":         Bedrock(model, e, m),
			} {
				if got != nil {
					t.Fatalf("%s(%q) = %v, want nil", name, e, got)
				}
			}
			return
		}

		// Req 3.3, 3.4: Anthropic budget and the max_tokens floor.
		ant := Anthropic(e, m)
		if m <= 1024 {
			if ant != nil {
				t.Fatalf("Anthropic(%q, %d) = %v, want nil", e, m, ant)
			}
		} else {
			want := map[string]any{"thinking": map[string]any{
				"type": "enabled", "budget_tokens": max(1024, min(AnthropicBudget[e], m-1)),
			}}
			if !reflect.DeepEqual(ant, want) {
				t.Fatalf("Anthropic(%q, %d) = %v, want %v", e, m, ant, want)
			}
			b := want["thinking"].(map[string]any)["budget_tokens"].(int)
			if b < 1024 || b >= m {
				t.Fatalf("Anthropic budget %d outside [1024, %d)", b, m)
			}
		}

		// Req 3.8, 3.11: Bedrock follows Anthropic only for Anthropic ids.
		if IsBedrockAnthropic(model) != isAnth {
			t.Fatalf("IsBedrockAnthropic(%q) = %v, want %v", model, !isAnth, isAnth)
		}
		bed := Bedrock(model, e, m)
		if isAnth {
			if !reflect.DeepEqual(bed, ant) {
				t.Fatalf("Bedrock(%q, %q, %d) = %v, want %v", model, e, m, bed, ant)
			}
		} else if bed != nil {
			t.Fatalf("Bedrock(%q, %q, %d) = %v, want nil", model, e, m, bed)
		}

		// Req 3.5: OpenAI Responses.
		wantResp := map[string]any{"reasoning": map[string]any{"effort": string(e), "summary": "auto"}}
		if got := OpenAIResponses(e); !reflect.DeepEqual(got, wantResp) {
			t.Fatalf("OpenAIResponses(%q) = %v, want %v", e, got, wantResp)
		}

		// Req 3.6: OpenAI-compatible.
		wantCompat := map[string]any{"reasoning_effort": string(e)}
		if got := Compat(e); !reflect.DeepEqual(got, wantCompat) {
			t.Fatalf("Compat(%q) = %v, want %v", e, got, wantCompat)
		}

		// Req 3.7: Google, with the google.fitThinking clamp written out.
		gb := GoogleBudget[e]
		if o > 0 && gb >= o {
			gb = o - 1
		}
		if gb < 512 {
			gb = 512
		}
		wantGoogle := map[string]any{"thinkingConfig": map[string]any{"includeThoughts": true, "thinkingBudget": gb}}
		if got := Google(e, o); !reflect.DeepEqual(got, wantGoogle) {
			t.Fatalf("Google(%q, %d) = %v, want %v", e, o, got, wantGoogle)
		}
	})
}

// Feature: reasoning-timeline-parity, Property 4: Per-provider reasoning mapping
// (rank part: unclamped budgets and effort ranks strictly increase).
//
// **Validates: Requirements 3.3, 3.7, 3.9**
func TestPropertyReasoningRanksIncrease(t *testing.T) {
	rank := map[string]int{}
	for i, e := range activeEfforts {
		rank[string(e)] = i
	}
	rapid.Check(t, func(t *rapid.T) {
		i := rapid.IntRange(0, len(activeEfforts)-2).Draw(t, "i")
		j := rapid.IntRange(i+1, len(activeEfforts)-1).Draw(t, "j")
		lo, hi := activeEfforts[i], activeEfforts[j]

		if AnthropicBudget[lo] >= AnthropicBudget[hi] {
			t.Fatalf("Anthropic budget %s=%d not below %s=%d", lo, AnthropicBudget[lo], hi, AnthropicBudget[hi])
		}
		if GoogleBudget[lo] >= GoogleBudget[hi] {
			t.Fatalf("Google budget %s=%d not below %s=%d", lo, GoogleBudget[lo], hi, GoogleBudget[hi])
		}
		resp := func(e provider.Effort) int {
			return rank[OpenAIResponses(e)["reasoning"].(map[string]any)["effort"].(string)]
		}
		if resp(lo) >= resp(hi) {
			t.Fatalf("OpenAI Responses rank %s not below %s", lo, hi)
		}
		compat := func(e provider.Effort) int { return rank[Compat(e)["reasoning_effort"].(string)] }
		if compat(lo) >= compat(hi) {
			t.Fatalf("Compat rank %s not below %s", lo, hi)
		}
	})
}
