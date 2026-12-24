package openaicompat_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

// roundtrip sends req to a server that replies with lines and returns the
// decoded request messages and the streamed parts.
func roundtrip(t *testing.T, cfg openaicompat.Config, req provider.Request, lines ...string) ([]map[string]any, []provider.Part) {
	t.Helper()
	var body struct {
		Messages []map[string]any `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		if len(lines) == 0 {
			lines = []string{`{"choices":[{"delta":{},"finish_reason":"stop"}]}`}
		}
		sse(w, lines...)
	}))
	defer srv.Close()
	cfg.BaseURL = srv.URL
	parts, err := collect(t, openaicompat.New(cfg), req)
	if err != nil {
		t.Fatal(err)
	}
	return body.Messages, parts
}

func thinking(text, sig string) []provider.Block {
	return []provider.Block{{Kind: provider.BlockThinking, Text: text, Signature: sig}}
}

func assistantWith(blocks []provider.Block) []provider.Message {
	return []provider.Message{
		{Role: provider.RoleUser, Text: "q"},
		{Role: provider.RoleAssistant, Text: "a", Blocks: blocks},
		{Role: provider.RoleUser, Text: "next"},
	}
}

func TestReplayDeepSeekReasoningContentIncludingEmpty(t *testing.T) {
	cfg := openaicompat.Config{Compat: openaicompat.Compat{ReasoningField: "reasoning_content"}}
	for _, text := range []string{"hmm", ""} {
		msgs, _ := roundtrip(t, cfg, provider.Request{Model: "deepseek-r", Reasoning: provider.EffortHigh,
			Messages: assistantWith(thinking(text, "openaicompat:text"))})
		v, ok := msgs[1]["reasoning_content"]
		if !ok || v != text {
			t.Fatalf("text %q: got %v ok=%v in %v", text, v, ok, msgs[1])
		}
	}
}

func TestNoReplayWhenEffortNone(t *testing.T) {
	cfg := openaicompat.Config{Compat: openaicompat.Compat{ReasoningField: "reasoning_content"}}
	msgs, _ := roundtrip(t, cfg, provider.Request{Model: "m", Reasoning: provider.EffortNone,
		Messages: assistantWith(thinking("x", "openaicompat:text"))})
	if _, ok := msgs[1]["reasoning_content"]; ok {
		t.Fatalf("replayed: %v", msgs[1])
	}
}

func TestOpenRouterDetailsEchoed(t *testing.T) {
	sig := `[{"type":"reasoning.encrypted","data":"abc","id":"r1","index":0}]`
	msgs, _ := roundtrip(t, openaicompat.Config{ID: "openrouter"}, provider.Request{Model: "x/y", Reasoning: provider.EffortHigh,
		Messages: assistantWith(thinking("", sig))})
	got, _ := json.Marshal(msgs[1]["reasoning_details"])
	if string(got) != `[{"data":"abc","id":"r1","index":0,"type":"reasoning.encrypted"}]` {
		t.Fatalf("details %s", got)
	}
}

func TestMistralBridgeMergeAndIDs(t *testing.T) {
	msgs, _ := roundtrip(t, openaicompat.Config{Mistral: true}, provider.Request{Model: "mistral-large",
		System: []string{"sys"},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "q"},
			{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "call_abc-123_long", Name: "t", Arguments: []byte("{}")}}},
			{Role: provider.RoleToolResult, ToolCallID: "call_abc-123_long", Text: "r"},
			{Role: provider.RoleUser, Text: "a"},
			{Role: provider.RoleUser, Text: "b"},
		}})
	roles := []string{}
	for _, m := range msgs {
		roles = append(roles, m["role"].(string))
	}
	if strings.Join(roles, ",") != "system,user,assistant,tool,assistant,user" {
		t.Fatalf("roles %v", roles)
	}
	if msgs[4]["content"] != "Done." || msgs[5]["content"] != "a\nb" {
		t.Fatalf("bridge/merge wrong: %v %v", msgs[4], msgs[5])
	}
	callID := msgs[2]["tool_calls"].([]any)[0].(map[string]any)["id"].(string)
	if !regexp.MustCompile(`^[A-Za-z0-9]{9}$`).MatchString(callID) || msgs[3]["tool_call_id"] != callID {
		t.Fatalf("ids: %q vs %v", callID, msgs[3]["tool_call_id"])
	}
}

func TestClaudeViaCompatIDsScrubbed(t *testing.T) {
	msgs, _ := roundtrip(t, openaicompat.Config{}, provider.Request{Model: "anthropic/claude-sonnet",
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "q"},
			{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "call.a:b", Name: "t", Arguments: []byte("{}")}}},
			{Role: provider.RoleToolResult, ToolCallID: "call.a:b", Text: "r"},
		}})
	callID := msgs[1]["tool_calls"].([]any)[0].(map[string]any)["id"].(string)
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(callID) || msgs[2]["tool_call_id"] != callID {
		t.Fatalf("ids: %q vs %v", callID, msgs[2]["tool_call_id"])
	}
}

func TestStreamReasoningDetailsRoundTrip(t *testing.T) {
	_, parts := roundtrip(t, openaicompat.Config{ID: "openrouter"}, provider.Request{Model: "x/y",
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}},
		`{"choices":[{"delta":{"reasoning_details":[{"type":"reasoning.text","text":"he","index":0}]}}]}`,
		`{"choices":[{"delta":{"reasoning_details":[{"type":"reasoning.text","text":"llo","index":0}]}}]}`,
		`{"choices":[{"delta":{"content":"hi"}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"stop"}]}`)
	var text, sig string
	var order []string
	for _, p := range parts {
		switch v := p.(type) {
		case provider.ReasoningDelta:
			text += v.Text
			order = append(order, "rd")
		case provider.ReasoningEnd:
			sig = v.Signature
			order = append(order, "re")
		case provider.TextDelta:
			order = append(order, "td")
		}
	}
	if text != "hello" || strings.Join(order, ",") != "rd,rd,re,td" {
		t.Fatalf("text %q order %v", text, order)
	}
	// The signature replays as one merged reasoning.text detail.
	msgs, _ := roundtrip(t, openaicompat.Config{ID: "openrouter"}, provider.Request{Model: "x/y", Reasoning: provider.EffortHigh,
		Messages: assistantWith(thinking(text, sig))})
	got, _ := json.Marshal(msgs[1]["reasoning_details"])
	if !strings.Contains(string(got), `"text":"hello"`) {
		t.Fatalf("details %s", got)
	}
}

func TestStreamPlainReasoningGetsMarker(t *testing.T) {
	_, parts := roundtrip(t, openaicompat.Config{}, provider.Request{Model: "m",
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}},
		`{"choices":[{"delta":{"reasoning_content":"t"}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"stop"}]}`)
	for _, p := range parts {
		if e, ok := p.(provider.ReasoningEnd); ok {
			if e.Signature == "" {
				t.Fatal("empty signature")
			}
			return
		}
	}
	t.Fatal("no ReasoningEnd")
}
