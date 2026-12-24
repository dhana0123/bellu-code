package openaicompat

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestReasoningDelta(t *testing.T) {
	cases := []struct {
		name        string
		in          reasoningFields
		field, text string
	}{
		{"content first", reasoningFields{ReasoningContent: "a", Reasoning: "b"}, "reasoning_content", "a"},
		{"reasoning", reasoningFields{Reasoning: "b", ReasoningText: "c"}, "reasoning", "b"},
		{"text", reasoningFields{ReasoningText: "c"}, "reasoning_text", "c"},
		{"deepseek empty", reasoningFields{ReasoningContent: ""}, "", ""},
	}
	for _, c := range cases {
		f, s := reasoningDelta(c.in)
		if f != c.field || s != c.text {
			t.Errorf("%s: got (%q,%q)", c.name, f, s)
		}
	}
}

func TestAppendDetailsMerges(t *testing.T) {
	got := appendDetails(nil, []detail{{"type": "reasoning.text", "text": "he", "index": 0.0}})
	got = appendDetails(got, []detail{
		{"type": "reasoning.text", "text": "llo", "index": 0.0, "signature": "s"},
		{"type": "reasoning.encrypted", "data": "x"},
		{"type": "reasoning.encrypted", "data": "y"},
		{"type": "reasoning.text", "text": "z", "index": 1.0},
	})
	if len(got) != 4 {
		t.Fatalf("len=%d %v", len(got), got)
	}
	if got[0]["text"] != "hello" || got[0]["signature"] != "s" {
		t.Fatalf("merge: %v", got[0])
	}
	if detailText(got, false) != "helloz" {
		t.Fatalf("text %q", detailText(got, false))
	}
}

func TestDetailTextKimiSummary(t *testing.T) {
	d := []detail{{"type": "summary", "summary": "S"}}
	if detailText(d, true) != "" || detailText(d, false) != "S" {
		t.Fatal("kimi summary visibility")
	}
}

func TestOpenRouterEncryptedRoundTrip(t *testing.T) {
	orig := []detail{
		{"type": "reasoning.text", "text": "t", "signature": "sig", "format": "anthropic-claude-v1", "index": 0.0},
		{"type": "reasoning.encrypted", "data": "opaque", "id": "x", "index": 1.0},
	}
	sig := encodeDetails(orig)
	if !reflect.DeepEqual(decodeDetails(sig), orig) {
		t.Fatal("round trip")
	}
	blocks := []provider.Block{{Kind: provider.BlockThinking, Text: "t", Signature: sig}}
	got := lowerReasoning(blocks, "", true, provider.EffortHigh)
	if !reflect.DeepEqual(got[fieldReasoningDetails], orig) {
		t.Fatalf("details changed: %v", got)
	}
	if _, ok := got["reasoning_content"]; ok {
		t.Fatal("unexpected scalar")
	}
	if decodeDetails("anthropic-sig-abc") != nil || decodeDetails("[1]") != nil {
		t.Fatal("foreign signature decoded")
	}
}

func TestLowerReasoningScalarAndOmit(t *testing.T) {
	b := []provider.Block{{Kind: provider.BlockThinking, Text: "a"}, {Kind: provider.BlockText, Text: "x"}, {Kind: provider.BlockThinking, Text: "b"}}
	got := lowerReasoning(b, "reasoning_content", false, provider.EffortLow)
	if !reflect.DeepEqual(got, map[string]any{"reasoning_content": "ab"}) {
		t.Fatalf("%v", got)
	}
	if lowerReasoning(b, "", false, provider.EffortLow) != nil {
		t.Fatal("field unset must omit")
	}
	if lowerReasoning(b, "reasoning_content", false, provider.EffortNone) != nil {
		t.Fatal("EffortNone must omit")
	}
	if lowerReasoning([]provider.Block{{Kind: provider.BlockText}}, "reasoning_content", false, provider.EffortLow) != nil {
		t.Fatal("no thinking must omit")
	}
	// DeepSeek: empty reasoning_content is still echoed.
	e := []provider.Block{{Kind: provider.BlockThinking}}
	if got := lowerReasoning(e, "reasoning_content", false, provider.EffortLow); got["reasoning_content"] != "" {
		t.Fatalf("%v", got)
	}
}

func TestLowerReasoningKimiDetails(t *testing.T) {
	sig := encodeDetails([]detail{{"type": "summary", "summary": "s", "index": 0.0}, {"type": "encrypted", "encrypted": "e", "index": 1.0}})
	b := []provider.Block{{Kind: provider.BlockThinking, Text: "think", Signature: sig}}
	got := lowerReasoning(b, "", false, provider.EffortHigh)
	if got["reasoning_content"] != "think" {
		t.Fatalf("%v", got)
	}
	want := []detail{{"type": "summary", "summary": "s"}, {"type": "encrypted", "encrypted": "e"}}
	if !reflect.DeepEqual(got[fieldReasoningDetails], want) {
		t.Fatalf("index not stripped: %v", got[fieldReasoningDetails])
	}
}
