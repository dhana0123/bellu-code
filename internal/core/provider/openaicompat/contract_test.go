package openaicompat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func TestToolChoiceNoneKeepsTools(t *testing.T) {
	tools := []provider.ToolSpec{{Name: "read"}}
	b := New(Config{}).buildBody(provider.Request{Model: "m", Tools: tools, ToolChoice: provider.ToolChoiceNone})
	if b["tool_choice"] != "none" || b["tools"] == nil {
		t.Fatalf("body = %v", b)
	}
	if b := New(Config{}).buildBody(provider.Request{Model: "m", Tools: tools}); b["tool_choice"] != nil {
		t.Fatalf("auto must send no tool_choice: %v", b["tool_choice"])
	}
}

func TestTooLongIsContextOverflow(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter){
		"http": func(w http.ResponseWriter) {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"This model's maximum context length is 8192 tokens. However, you requested 9000 tokens."}}`)
		},
		"stream code": func(w http.ResponseWriter) {
			fmt.Fprint(w, "data: {\"error\":{\"code\":\"context_length_exceeded\",\"message\":\"too big\"}}\n\n")
		},
		"stream text": func(w http.ResponseWriter) {
			fmt.Fprint(w, "data: {\"error\":{\"message\":\"request (9000 tokens) exceeds the available context size (8192 tokens)\"}}\n\n")
		},
	}
	for name, reply := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reply(w) }))
		var err error
		for _, e := range New(Config{BaseURL: srv.URL}).Stream(t.Context(), provider.Request{Model: "m"}) {
			if e != nil {
				err = e
				break
			}
		}
		srv.Close()
		if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindContextOverflow || pe.Retryable {
			t.Errorf("%s: %#v", name, err)
		}
	}
}

func TestUnknownFinishReason(t *testing.T) {
	for r, want := range map[string]provider.FinishReason{
		"stop": provider.FinishStop, "tool_calls": provider.FinishToolCalls, "length": provider.FinishLength,
		"content_filter": provider.FinishError, "brand_new_reason": provider.FinishUnknown,
	} {
		if got := mapReason(r, false); got != want {
			t.Errorf("%s: %s, want %s", r, got, want)
		}
	}
	if mapReason("stop", true) != provider.FinishToolCalls {
		t.Error("stop with calls is tool_calls")
	}
}

func cacheRequest(model string) provider.Request {
	return provider.Request{
		Model:  model,
		System: []string{"agent", "baseline"},
		Tools:  []provider.ToolSpec{{Name: "read"}, {Name: "edit"}},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "q"},
			{Role: provider.RoleAssistant, Text: "a"},
			{Role: provider.RoleUser, Text: "next"},
		},
		Cache: provider.CachePlan{Key: "ses_1"},
	}
}

func TestCacheHintsPerPreset(t *testing.T) {
	raw := func(p *Provider, model string) string {
		b, _ := json.Marshal(p.buildBody(cacheRequest(model)))
		return string(b)
	}
	// The generic adapter sends neither key nor marks.
	if s := raw(New(Config{}), "anthropic/claude-x"); strings.Contains(s, "cache_control") || strings.Contains(s, "prompt_cache_key") {
		t.Fatalf("generic: %s", s)
	}
	if b := New(Config{CacheKey: true}).buildBody(cacheRequest("m")); b["prompt_cache_key"] != "ses_1" {
		t.Fatalf("key preset: %v", b["prompt_cache_key"])
	}

	gw := New(Config{Gateway: true})
	b := gw.buildBody(cacheRequest("anthropic/claude-x"))
	msgs := b["messages"].([]wireMessage)
	marked := func(m wireMessage) bool {
		parts, ok := m.Content.([]map[string]any)
		return ok && parts[0]["cache_control"] != nil
	}
	// system agent, system baseline, user, assistant, user
	if !marked(msgs[0]) || !marked(msgs[1]) || marked(msgs[2]) || marked(msgs[3]) || !marked(msgs[4]) {
		t.Fatalf("messages = %#v", msgs)
	}
	if tools := b["tools"].([]map[string]any); tools[0]["cache_control"] != nil || tools[1]["cache_control"] == nil {
		t.Fatalf("tools = %v", tools)
	}
	if s := raw(gw, "anthropic/claude-x"); strings.Count(s, "cache_control") != 4 {
		t.Fatalf("anthropic marks: %s", s)
	}
	// Qwen: system and last message, no tool mark.
	s := raw(gw, "qwen/qwen3-coder")
	if strings.Count(s, "cache_control") != 3 {
		t.Fatalf("qwen marks: %s", s)
	}
	if tools := gw.buildBody(cacheRequest("qwen/qwen3-coder"))["tools"].([]map[string]any); tools[1]["cache_control"] != nil {
		t.Fatal("qwen tool marked")
	}
	if s := raw(gw, "openai/gpt-5"); strings.Contains(s, "cache_control") {
		t.Fatalf("other model marked: %s", s)
	}
}
