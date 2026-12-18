package anthropic

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestToolChoiceNoneKeepsTools(t *testing.T) {
	tools := []provider.ToolSpec{{Name: "read"}}
	b := New(Config{}).buildBody(provider.Request{Model: "m", Tools: tools, ToolChoice: provider.ToolChoiceNone})
	if tc, _ := b["tool_choice"].(map[string]any); tc["type"] != "none" || b["tools"] == nil {
		t.Fatalf("body = %v", b)
	}
	if b := New(Config{}).buildBody(provider.Request{Model: "m", Tools: tools}); b["tool_choice"] != nil {
		t.Fatalf("auto must send no tool_choice: %v", b["tool_choice"])
	}
}

func TestTooLongIsContextOverflow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 210000 tokens > 200000 maximum"}}`)
	}))
	defer srv.Close()
	_, err := collect(t, New(Config{BaseURL: srv.URL}), provider.Request{Model: "m"})
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow || pe.Retryable {
		t.Fatalf("http: %#v", err)
	}
	for _, typ := range []string{"request_too_large", "invalid_request_error"} {
		e := streamError("anthropic", "m", typ, "prompt is too long")
		if pe := e.(*provider.Error); pe.Kind != provider.KindContextOverflow {
			t.Errorf("stream %s: %+v", typ, pe)
		}
	}
}

func TestUnknownStopReason(t *testing.T) {
	for r, want := range map[string]provider.FinishReason{
		"end_turn": provider.FinishStop, "tool_use": provider.FinishToolCalls, "max_tokens": provider.FinishLength,
		"refusal": provider.FinishError, "brand_new_reason": provider.FinishUnknown,
	} {
		if got := mapReason(r, false); got != want {
			t.Errorf("%s: %s, want %s", r, got, want)
		}
	}
	if mapReason("", true) != provider.FinishToolCalls || mapReason("", false) != provider.FinishStop {
		t.Error("missing stop_reason must fall back to the calls seen")
	}
}

func cacheRequest() provider.Request {
	return provider.Request{
		Model:  "claude-x",
		System: []string{"agent", "guidance", "baseline"},
		Tools:  []provider.ToolSpec{{Name: "read"}, {Name: "edit"}},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "q"},
			{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "c1", Name: "read", Arguments: []byte(`{}`)}}},
			{Role: provider.RoleToolResult, ToolCallID: "c1", Text: "out"},
		},
		Cache: provider.CachePlan{Key: "ses_1"},
	}
}

func TestCacheMarksInBody(t *testing.T) {
	b := New(Config{}).buildBody(cacheRequest())
	raw, _ := json.Marshal(b)
	if n := strings.Count(string(raw), `"cache_control"`); n != 4 {
		t.Fatalf("%d marks in %s", n, raw)
	}
	eph := map[string]any{"type": "ephemeral"}
	tools := b["tools"].([]map[string]any)
	if tools[0]["cache_control"] != nil || !reflect.DeepEqual(tools[1]["cache_control"], eph) {
		t.Fatalf("tools = %v", tools)
	}
	sys := b["system"].([]block)
	if sys[0]["cache_control"] == nil || sys[1]["cache_control"] != nil || sys[2]["cache_control"] == nil {
		t.Fatalf("system = %v", sys)
	}
	msgs := b["messages"].([]wireMessage)
	last := msgs[len(msgs)-1].Content
	if last[len(last)-1]["cache_control"] == nil || msgs[0].Content[0]["cache_control"] != nil {
		t.Fatalf("messages = %v", msgs)
	}
	if strings.Contains(string(raw), "ses_1") {
		t.Fatal("the cache key is not sent")
	}

	req := cacheRequest()
	req.Cache.TTL = "1h"
	tools = New(Config{}).buildBody(req)["tools"].([]map[string]any)
	if !reflect.DeepEqual(tools[1]["cache_control"], map[string]any{"type": "ephemeral", "ttl": "1h"}) {
		t.Fatalf("ttl mark = %v", tools[1]["cache_control"])
	}
	req.Cache.Off = true
	raw, _ = json.Marshal(New(Config{}).buildBody(req))
	if strings.Contains(string(raw), "cache_control") {
		t.Fatalf("off sends marks: %s", raw)
	}
}
