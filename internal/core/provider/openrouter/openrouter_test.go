package openrouter_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openrouter"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

// The preset sends the cache key and, as a gateway, marks only the models
// whose upstream needs them.
func TestPresetCacheHints(t *testing.T) {
	bodies := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies <- string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	p := openrouter.New(openrouter.Config{BaseURL: srv.URL, APIKey: func() string { return "k" }})
	send := func(model string) string {
		t.Helper()
		req := provider.Request{Model: model, System: []string{"s"}, Tools: []provider.ToolSpec{{Name: "read"}},
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}, Cache: provider.CachePlan{Key: "ses_1"}}
		if _, err := streamprop.Collect(p.Stream(context.Background(), req)); err != nil {
			t.Fatal(err)
		}
		return <-bodies
	}
	b := send("anthropic/claude-x")
	if !strings.Contains(b, `"prompt_cache_key":"ses_1"`) || strings.Count(b, "cache_control") != 3 {
		t.Fatalf("anthropic body: %s", b)
	}
	if b := send("openai/gpt-5"); !strings.Contains(b, `"prompt_cache_key":"ses_1"`) || strings.Contains(b, "cache_control") {
		t.Fatalf("openai body: %s", b)
	}
}

// The output limit goes in max_completion_tokens, as OpenCode sends it to
// OpenRouter (found by the offline parity run); a catalog field still wins.
func TestMaxTokensField(t *testing.T) {
	bodies := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies <- string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	p := openrouter.New(openrouter.Config{BaseURL: srv.URL, APIKey: func() string { return "k" }})
	send := func(info *provider.ModelInfo) string {
		t.Helper()
		req := provider.Request{Model: "anthropic/claude-x", MaxOut: 4096, Info: info,
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}}
		if _, err := streamprop.Collect(p.Stream(context.Background(), req)); err != nil {
			t.Fatal(err)
		}
		return <-bodies
	}
	if b := send(nil); !strings.Contains(b, `"max_completion_tokens":4096`) || strings.Contains(b, `"max_tokens"`) {
		t.Fatalf("default body: %s", b)
	}
	if b := send(&provider.ModelInfo{ID: "anthropic/claude-x", MaxTokensField: "max_tokens"}); !strings.Contains(b, `"max_tokens":4096`) {
		t.Fatalf("catalog field body: %s", b)
	}
}
