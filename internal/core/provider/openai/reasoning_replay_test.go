package openai_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
)

// A reasoning item with encrypted content ends its reasoning part with a
// signature, and a later request replays it before the tool call, as
// OpenCode's openai-responses lowering does (found by the offline parity run).
func TestReasoningItemRoundTrip(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		bodies = append(bodies, body)
		sse(w,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1"}}`,
			`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","delta":"think"}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"think"}],"encrypted_content":"ENC"}}`,
			`{"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"read","arguments":"{}"}}`,
			`{"type":"response.completed","response":{"output":[]}}`)
	}))
	defer srv.Close()
	p := openai.New(openai.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }})
	parts, err := collect(p, provider.Request{Model: "gpt-x", Reasoning: provider.EffortMedium,
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}})
	if err != nil {
		t.Fatal(err)
	}
	var sig string
	for _, pt := range parts {
		if e, ok := pt.(provider.ReasoningEnd); ok {
			sig = e.Signature
		}
	}
	if sig == "" {
		t.Fatalf("no signed ReasoningEnd in %#v", parts)
	}

	history := []provider.Message{
		{Role: provider.RoleUser, Text: "q"},
		{Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "call_1", Name: "read", Arguments: []byte("{}")}},
			Blocks: []provider.Block{
				{Kind: provider.BlockThinking, Text: "think", Signature: sig},
				{Kind: provider.BlockThinking, Text: "other", Signature: "anthropic-sig"},
			}},
		{Role: provider.RoleToolResult, ToolCallID: "call_1", Text: "ok"},
	}
	inputOf := func(effort provider.Effort) []any {
		bodies = nil
		if _, err := collect(p, provider.Request{Model: "gpt-x", Reasoning: effort, Messages: history}); err != nil {
			t.Fatal(err)
		}
		in, _ := bodies[0]["input"].([]any)
		return in
	}

	in := inputOf(provider.EffortMedium)
	if len(in) != 4 {
		t.Fatalf("input = %v, want user, reasoning, function_call, output", in)
	}
	r, _ := in[1].(map[string]any)
	if r["type"] != "reasoning" || r["id"] != "rs_1" || r["encrypted_content"] != "ENC" {
		t.Fatalf("reasoning item = %v", r)
	}
	if s, _ := r["summary"].([]any); len(s) != 1 || s[0].(map[string]any)["text"] != "think" {
		t.Fatalf("summary = %v", r["summary"])
	}
	if fc, _ := in[2].(map[string]any); fc["type"] != "function_call" {
		t.Fatalf("item after reasoning = %v", fc)
	}

	// Reasoning off (an explicit off or the reasoning-off fallback) drops the replay.
	for _, e := range []provider.Effort{provider.EffortOff, provider.EffortNoReasoning} {
		for _, it := range inputOf(e) {
			if it.(map[string]any)["type"] == "reasoning" {
				t.Fatalf("effort %q replayed %v", e, it)
			}
		}
	}
}

// A reasoning item without encrypted content cannot be replayed statelessly
// and leaves no signature.
func TestReasoningItemWithoutEncryptedContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w,
			`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","delta":"think"}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[]}}`,
			`{"type":"response.completed","response":{"output":[]}}`)
	}))
	defer srv.Close()
	p := openai.New(openai.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }})
	parts, err := collect(p, provider.Request{Model: "gpt-x", Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, pt := range parts {
		if e, ok := pt.(provider.ReasoningEnd); ok && e.Signature != "" {
			t.Fatalf("unexpected signature %q", e.Signature)
		}
	}
}
