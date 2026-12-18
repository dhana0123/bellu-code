package anthropic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

const sseText = `event: message_start
data: {"type":"message_start","message":{"usage":{"input_tokens":10,"cache_read_input_tokens":5,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hel"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"lo"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: content_block_start
data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"read","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"a.go\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":2}

event: ping
data: {"type":"ping"}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}

event: message_stop
data: {"type":"message_stop"}

`

func collect(t *testing.T, p *Provider, req provider.Request) ([]provider.Part, error) {
	t.Helper()
	var parts []provider.Part
	for part, err := range p.Stream(context.Background(), req) {
		if err != nil {
			return parts, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func TestStreamAndRequestShape(t *testing.T) {
	var gotBody map[string]any
	var gotHeader http.Header
	var gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader, gotURL = r.Header.Clone(), r.URL.String()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseText)
	}))
	defer srv.Close()

	p := New(Config{BaseURL: srv.URL, APIKey: func() string { return "k" }})
	req := provider.Request{
		Model:  "claude-x",
		System: []string{"be brief"},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "hi"},
			{Role: provider.RoleAssistant, Text: "ok", ToolCalls: []provider.ToolCall{
				{ID: "a.b", Name: "read", Arguments: []byte(`{"p":1}`)},
				{ID: "c", Name: "read"},
			}},
			{Role: provider.RoleToolResult, ToolCallID: "a.b", Text: "r1"},
			{Role: provider.RoleToolResult, ToolCallID: "c", Text: "boom", IsError: true},
		},
		Tools:   []provider.ToolSpec{{Name: "read", Description: "d"}},
		Options: map[string]any{"thinking": map[string]any{"type": "enabled", "budgetTokens": 10}},
	}
	parts, err := collect(t, p, req)
	if err != nil {
		t.Fatal(err)
	}

	if gotURL != "/messages?beta=true" {
		t.Errorf("url = %q", gotURL)
	}
	if gotHeader.Get("x-api-key") != "k" || gotHeader.Get("anthropic-version") != "2023-06-01" ||
		gotHeader.Get("anthropic-beta") != InterleavedThinkingBeta {
		t.Errorf("headers = %v", gotHeader)
	}
	if gotBody["max_tokens"].(float64) != DefaultMaxTokens || gotBody["stream"] != true {
		t.Errorf("body = %v", gotBody)
	}
	th := gotBody["thinking"].(map[string]any)
	if th["budget_tokens"].(float64) != 1024 || th["budgetTokens"] != nil {
		t.Errorf("thinking = %v", th)
	}
	msgs := gotBody["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages = %d: %v", len(msgs), msgs)
	}
	asst := msgs[1].(map[string]any)["content"].([]any)
	if asst[1].(map[string]any)["id"] != "a_b" || asst[2].(map[string]any)["input"] == nil {
		t.Errorf("assistant = %v", asst)
	}
	results := msgs[2].(map[string]any)["content"].([]any)
	if len(results) != 2 || results[1].(map[string]any)["is_error"] != true {
		t.Errorf("results = %v", results)
	}
	if gotBody["tools"].([]any)[0].(map[string]any)["input_schema"] == nil {
		t.Errorf("tools = %v", gotBody["tools"])
	}

	var text, reason, input strings.Builder
	var starts []provider.ToolInputStart
	var calls []provider.ToolCall
	var fin provider.Finish
	for _, part := range parts {
		switch v := part.(type) {
		case provider.TextDelta:
			text.WriteString(v.Text)
		case provider.ReasoningDelta:
			reason.WriteString(v.Text)
		case provider.ToolInputStart:
			starts = append(starts, v)
		case provider.ToolInputDelta:
			if v.ID != "toolu_1" || len(calls) > 0 {
				t.Errorf("delta %+v after %d calls", v, len(calls))
			}
			input.WriteString(v.Text)
		case provider.ToolCall:
			calls = append(calls, v)
		case provider.Finish:
			fin = v
		}
	}
	// Requirement 22.2: tool input streams before the complete call.
	if len(starts) != 1 || starts[0] != (provider.ToolInputStart{ID: "toolu_1", Name: calls0Name(calls)}) || input.String() != `{"path":"a.go"}` {
		t.Errorf("tool input starts=%+v deltas=%q", starts, input.String())
	}
	if text.String() != "Hello" || reason.String() != "hmm" {
		t.Errorf("text=%q reasoning=%q", text.String(), reason.String())
	}
	if len(calls) != 1 || calls[0].ID != "toolu_1" || string(calls[0].Arguments) != `{"path":"a.go"}` {
		t.Errorf("calls = %+v", calls)
	}
	if fin.Reason != provider.FinishToolCalls || fin.InputTokens != 15 || fin.OutputTokens != 42 ||
		fin.CacheReadTokens != 5 || fin.CacheWriteTokens != 0 {
		t.Errorf("finish = %+v", fin)
	}
	if _, ok := parts[len(parts)-1].(provider.Finish); !ok {
		t.Errorf("last part is not Finish")
	}
}

func TestHTTPErrorClassified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
	}))
	defer srv.Close()
	_, err := collect(t, New(Config{BaseURL: srv.URL}), provider.Request{Model: "m"})
	pe, ok := err.(*provider.Error)
	if !ok || pe.Kind != provider.KindRateLimit || !pe.Retryable || !strings.Contains(pe.Message, "slow down") {
		t.Fatalf("err = %#v", err)
	}
}

func TestStreamErrorEventAndDrop(t *testing.T) {
	cases := []struct {
		body string
		kind provider.ErrKind
	}{
		{"data: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"busy\"}}\n\n", provider.KindServer},
		{"data: {\"type\":\"message_start\",\"message\":{}}\n\n", provider.KindDropped},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, c.body)
		}))
		_, err := collect(t, New(Config{BaseURL: srv.URL}), provider.Request{Model: "m"})
		srv.Close()
		pe, ok := err.(*provider.Error)
		if !ok || pe.Kind != c.kind || !pe.Retryable {
			t.Errorf("body %q: err = %#v", c.body, err)
		}
	}
}

func TestAuthTokenUsesBearer(t *testing.T) {
	var h http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h = r.Header.Clone()
		_, _ = io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	_, _ = collect(t, New(Config{BaseURL: srv.URL, AuthToken: func() string { return "tok" }}), provider.Request{Model: "m"})
	if h.Get("Authorization") != "Bearer tok" || h.Get("x-api-key") != "" {
		t.Errorf("headers = %v", h)
	}
}

func TestCacheUsageCountedInInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":4,\"cache_read_input_tokens\":100,\"cache_creation_input_tokens\":20,\"output_tokens\":1}}}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":9}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	p := New(Config{BaseURL: srv.URL, APIKey: func() string { return "k" }})
	var last provider.Usage
	var fin provider.Finish
	for part, err := range p.Stream(context.Background(), provider.Request{Model: "m", Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}}) {
		if err != nil {
			t.Fatal(err)
		}
		switch v := part.(type) {
		case provider.Usage:
			last = v
		case provider.Finish:
			fin = v
		}
	}
	want := provider.Usage{InputTokens: 124, OutputTokens: 9, CacheReadTokens: 100, CacheWriteTokens: 20}
	if last != want {
		t.Errorf("usage = %+v, want %+v", last, want)
	}
	if fin.InputTokens != 124 || fin.OutputTokens != 9 || fin.CacheReadTokens != 100 || fin.CacheWriteTokens != 20 {
		t.Errorf("finish = %+v", fin)
	}
}

func calls0Name(calls []provider.ToolCall) string {
	if len(calls) == 0 {
		return ""
	}
	return calls[0].Name
}
