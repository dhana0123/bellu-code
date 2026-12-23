package streamprop

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// A thinking script expects one ReasoningEnd per Reasoning item, in place,
// and one RedactedReasoning per Redacted item.
func TestThinkingExpected(t *testing.T) {
	s := Script{Thinking: true, Items: []Item{
		{Kind: Reasoning, Chunks: []string{"a", "b"}, Signature: "sig1"},
		{Kind: Reasoning, Chunks: []string{"c"}},
		{Kind: Redacted, Data: "xyz"},
		{Kind: Text, Chunks: []string{"t"}},
	}}
	want := []provider.Part{
		provider.ReasoningDelta{Text: "ab"},
		provider.ReasoningEnd{Signature: "sig1"},
		provider.ReasoningDelta{Text: "c"},
		provider.ReasoningEnd{},
		provider.RedactedReasoning{Data: "xyz"},
		provider.TextDelta{Text: "t"},
		provider.Finish{Reason: provider.FinishStop},
	}
	if got := s.Expected(); !SameParts(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

// Scripts drawn by Gen never contain thinking-only items, and Check accepts
// their expected parts with ReasoningEnd parts mixed in.
func TestGenIgnoresReasoningEnd(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := Gen(false).Draw(t, "script")
		if s.Thinking {
			t.Fatal("Gen drew a thinking script")
		}
		var parts []provider.Part
		for _, p := range s.Expected() {
			parts = append(parts, p)
			if _, ok := p.(provider.ReasoningDelta); ok {
				parts = append(parts, provider.ReasoningEnd{Signature: "s"})
			}
		}
		for _, it := range s.Items {
			if it.Kind == Redacted || it.Signature != "" {
				t.Fatalf("Gen drew thinking-only item %#v", it)
			}
		}
		Check(t, s, parts, nil)
	})
}

// Check accepts the expected parts of every GenThinking script.
func TestGenThinkingSelfCheck(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := GenThinking(false).Draw(t, "script")
		Check(t, s, s.Expected(), nil)
	})
}
