package xai_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
	"github.com/dhana0123/bellu-code/internal/core/provider/xai"
)

type seen struct {
	path, auth, body string
}

func newServer(t *testing.T, status int, reply string) (*httptest.Server, chan seen) {
	t.Helper()
	ch := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ch <- seen{path: r.URL.Path, auth: r.Header.Get("Authorization"), body: string(b)}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, reply)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, ch
}

const okStream = "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n" +
	"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"prompt_tokens_details\":{\"cached_tokens\":4}}}\n\n" +
	"data: [DONE]\n\n"

var chatInfo = &provider.ModelInfo{ProviderID: "xai", ID: "grok-4", Package: "@opencode/ai/providers/openai-compatible"}

func TestDefaults(t *testing.T) {
	p := xai.New(xai.Config{})
	if p.ID() != "xai" || !p.NeedsCredentials() {
		t.Fatalf("id %q needs %v", p.ID(), p.NeedsCredentials())
	}
}

// The key goes in a bearer header, the cache key in the body, and no cache
// marks are sent; usage with cached tokens comes back.
func TestStream(t *testing.T) {
	srv, ch := newServer(t, http.StatusOK, okStream)
	p := xai.New(xai.Config{BaseURL: srv.URL + "/v1", APIKey: func() string { return "xk" }})
	req := provider.Request{Model: "grok-4", Info: chatInfo, System: []string{"s"}, Tools: []provider.ToolSpec{{Name: "read"}},
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}, Cache: provider.CachePlan{Key: "ses_1"}}
	parts, err := streamprop.Collect(p.Stream(context.Background(), req))
	if err != nil {
		t.Fatal(err)
	}
	s := <-ch
	if s.path != "/v1/chat/completions" || s.auth != "Bearer xk" {
		t.Fatalf("path %q auth %q", s.path, s.auth)
	}
	if !strings.Contains(s.body, `"prompt_cache_key":"ses_1"`) || strings.Contains(s.body, "cache_control") {
		t.Fatalf("body %s", s.body)
	}
	var text string
	var usage provider.Usage
	for _, part := range parts {
		switch v := part.(type) {
		case provider.TextDelta:
			text += v.Text
		case provider.Usage:
			usage = v
		}
	}
	if text != "hi" || usage.CacheReadTokens != 4 {
		t.Fatalf("text %q usage %+v", text, usage)
	}
}

func TestStatusErrors(t *testing.T) {
	srv, _ := newServer(t, http.StatusUnauthorized, `{"error":{"message":"bad key"}}`)
	p := xai.New(xai.Config{BaseURL: srv.URL, APIKey: func() string { return "xk" }})
	_, err := streamprop.Collect(p.Stream(context.Background(), provider.Request{Model: "grok-4", Info: chatInfo}))
	pe, ok := err.(*provider.Error)
	if !ok || pe.Kind != provider.KindAuth || pe.Provider != "xai" {
		t.Fatalf("err %#v", err)
	}
}

// Without a chat catalog package the model goes to /responses with a bearer
// key and the Responses body.
func TestStreamResponses(t *testing.T) {
	reply := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"output\":[],\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n"
	srv, ch := newServer(t, http.StatusOK, reply)
	p := xai.New(xai.Config{BaseURL: srv.URL + "/v1", APIKey: func() string { return "xk" }})
	req := provider.Request{Model: "grok-4", Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}}
	if _, err := streamprop.Collect(p.Stream(context.Background(), req)); err != nil {
		t.Fatal(err)
	}
	s := <-ch
	if s.path != "/v1/responses" || s.auth != "Bearer xk" || !strings.Contains(s.body, `"input":[`) {
		t.Fatalf("path %q auth %q body %s", s.path, s.auth, s.body)
	}
}
