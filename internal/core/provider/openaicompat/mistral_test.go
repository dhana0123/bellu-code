package openaicompat

import (
	"testing"

	"pgregory.net/rapid"
)

func TestMistralRulesExamples(t *testing.T) {
	in := []wireMessage{
		{Role: "assistant", Content: ""},
		{Role: "tool", Content: "r", ToolCallID: "1"},
		{Role: "user", Content: "a"},
		{Role: "user", Content: "b"},
		{Role: "user", Content: []map[string]any{{"type": "text", "text": "c"}}},
	}
	out := mistralRules(in)
	if len(out) != 4 || out[2].Role != "assistant" || out[2].Content != "Done." {
		t.Fatalf("unexpected %+v", out)
	}
	parts, ok := out[3].Content.([]map[string]any)
	if !ok || len(parts) != 2 || parts[0]["text"] != "a\nb" || parts[1]["text"] != "c" {
		t.Fatalf("merge wrong: %+v", out[3].Content)
	}
	if got := mistralRules([]wireMessage{{Role: "user", Content: "a"}, {Role: "user", Content: "b"}}); len(got) != 1 || got[0].Content != "a\nb" {
		t.Fatalf("string merge: %+v", got)
	}
}

// Feature: adaptive-model-layer, Property 23: Mistral message order
// **Validates: Requirements 8.6, 8.7**
func TestMistralRulesProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		roles := rapid.SliceOf(rapid.SampledFrom([]string{"user", "assistant", "tool", "system"})).Draw(t, "roles")
		var in []wireMessage
		for i, r := range roles {
			var c any = "m"
			if i%3 == 0 {
				c = []map[string]any{{"type": "text", "text": "p"}}
			}
			in = append(in, wireMessage{Role: r, Content: c})
		}
		out := mistralRules(in)
		for i := 1; i < len(out); i++ {
			if out[i-1].Role == "tool" && out[i].Role == "user" {
				t.Fatalf("tool followed by user at %d", i)
			}
			if out[i-1].Role == "user" && out[i].Role == "user" {
				t.Fatalf("adjacent users at %d", i)
			}
		}
	})
}
