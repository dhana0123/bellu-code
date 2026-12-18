package openai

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
	frames := map[string]string{
		"http":         "",
		"failed frame": `{"type":"response.failed","response":{"error":{"code":"context_length_exceeded","message":"Your input exceeds the context window of this model."}}}`,
		"error frame":  `{"type":"error","code":"context_length_exceeded","message":"too big"}`,
	}
	for name, frame := range frames {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if frame == "" {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"This model's maximum context length is 128000 tokens.","code":"context_length_exceeded"}}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: %s\n\n", frame)
		}))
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

func TestUnknownIncompleteReason(t *testing.T) {
	for r, want := range map[string]provider.FinishReason{
		"": provider.FinishStop, "max_output_tokens": provider.FinishLength,
		"content_filter": provider.FinishError, "brand_new_reason": provider.FinishUnknown,
	} {
		if got := mapReason(r, false); got != want {
			t.Errorf("%q: %s, want %s", r, got, want)
		}
	}
	if mapReason("", true) != provider.FinishToolCalls {
		t.Error("a completed response with calls is tool_calls")
	}
}

func TestPromptCacheKey(t *testing.T) {
	req := provider.Request{Model: "gpt-x", System: []string{"s"}, Tools: []provider.ToolSpec{{Name: "read"}},
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}, Cache: provider.CachePlan{Key: "ses_1"}}
	b := New(Config{}).buildBody(req)
	if b["prompt_cache_key"] != "ses_1" {
		t.Fatalf("prompt_cache_key = %v", b["prompt_cache_key"])
	}
	if raw, _ := json.Marshal(b); strings.Contains(string(raw), "cache_control") {
		t.Fatalf("marks sent: %s", raw)
	}
	req.Cache.Off = true
	if b := New(Config{}).buildBody(req); b["prompt_cache_key"] != nil {
		t.Fatalf("off sends key %v", b["prompt_cache_key"])
	}
}
