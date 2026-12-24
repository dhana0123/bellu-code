package openaicompat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/bellu"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
	"github.com/dhana0123/bellu-code/internal/core/provider/openrouter"
)

func sse(w http.ResponseWriter, lines ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, l := range lines {
		fmt.Fprintf(w, "data: %s\n\n", l)
	}
}

func collect(t *testing.T, p provider.Provider, req provider.Request) ([]provider.Part, error) {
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

func TestStreamTextToolCallsUsage(t *testing.T) {
	var gotBody map[string]any
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		sse(w,
			`{"choices":[{"delta":{"reasoning_content":"think"}}]}`,
			`{"choices":[{"delta":{"content":"Hel"}}]}`,
			`{"choices":[{"delta":{"content":"lo"}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"read","arguments":"{\"pa"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"th\":\"a\"}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3}}`,
			`[DONE]`)
	}))
	defer srv.Close()

	p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }})
	parts, err := collect(t, p, provider.Request{
		Model:    "m",
		System:   []string{"sys"},
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}},
		Tools:    []provider.ToolSpec{{Name: "read", Description: "d"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.Part{
		provider.ReasoningDelta{Text: "think"},
		provider.ReasoningEnd{Signature: "openaicompat:text"},
		provider.TextDelta{Text: "Hel"},
		provider.TextDelta{Text: "lo"},
		provider.ToolInputStart{ID: "c1", Name: "read"},
		provider.ToolInputDelta{ID: "c1", Text: `{"pa`},
		provider.ToolInputDelta{ID: "c1", Text: `th":"a"}`},
		provider.ToolCall{ID: "c1", Name: "read", Arguments: []byte(`{"path":"a"}`)},
		provider.Usage{InputTokens: 7, OutputTokens: 3},
		provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 7, OutputTokens: 3},
	}
	if fmt.Sprintf("%#v", parts) != fmt.Sprintf("%#v", want) {
		t.Fatalf("parts\n got %#v\nwant %#v", parts, want)
	}
	if gotAuth != "Bearer k" || gotPath != "/v1/chat/completions" {
		t.Fatalf("auth=%q path=%q", gotAuth, gotPath)
	}
	if gotBody["stream"] != true || gotBody["model"] != "m" {
		t.Fatalf("body %v", gotBody)
	}
	if msgs := gotBody["messages"].([]any); len(msgs) != 2 {
		t.Fatalf("messages %v", msgs)
	}
}

func TestStatusErrors(t *testing.T) {
	cases := []struct {
		status int
		kind   provider.ErrKind
		retry  bool
	}{
		{429, provider.KindRateLimit, true},
		{500, provider.KindServer, true},
		{401, provider.KindAuth, false},
		{422, provider.KindInvalidRequest, false},
		{404, provider.KindUnknownModel, false},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(`{"error":{"message":"nope"}}`))
		}))
		_, err := collect(t, openaicompat.New(openaicompat.Config{ID: "x", BaseURL: srv.URL}), provider.Request{Model: "m"})
		srv.Close()
		pe, ok := err.(*provider.Error)
		if !ok || pe.Kind != c.kind || pe.Retryable != c.retry || pe.Status != c.status || pe.Provider != "x" || pe.Model != "m" || pe.Message != "nope" {
			t.Fatalf("status %d: %#v", c.status, err)
		}
	}
}

func TestDroppedWithoutFinish(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `{"choices":[{"delta":{"content":"a"}}]}`)
	}))
	defer srv.Close()
	parts, err := collect(t, openaicompat.New(openaicompat.Config{BaseURL: srv.URL}), provider.Request{Model: "m"})
	pe, _ := err.(*provider.Error)
	if pe == nil || pe.Kind != provider.KindDropped || !pe.Retryable || len(parts) != 1 {
		t.Fatalf("parts=%v err=%v", parts, err)
	}
}

func TestIdleTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `{"choices":[{"delta":{"content":"a"}}]}`)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL, IdleTimeout: 150 * time.Millisecond})
	_, err := collect(t, p, provider.Request{Model: "m"})
	pe, _ := err.(*provider.Error)
	if pe == nil || pe.Kind != provider.KindTimeout {
		t.Fatalf("err=%v", err)
	}
}

func TestBelluDisabledWhenUnset(t *testing.T) {
	if _, ok := bellu.New(bellu.Config{}); ok {
		t.Fatal("expected disabled")
	}
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		sse(w, `{"choices":[{"delta":{"content":"x"},"finish_reason":"stop"}]}`, `[DONE]`)
	}))
	defer srv.Close()
	p, ok := bellu.New(bellu.Config{Inference: srv.URL + "/inf"})
	if !ok || p.ID() != "bellu" || !p.NeedsCredentials() {
		t.Fatal("bad bellu provider")
	}
	if _, err := collect(t, p, provider.Request{Model: "m"}); err != nil || path != "/inf/chat/completions" {
		t.Fatalf("err=%v path=%q", err, path)
	}
}

func TestOpenRouterDefaults(t *testing.T) {
	p := openrouter.New(openrouter.Config{})
	if p.ID() != "openrouter" || p.Endpoint() != "https://openrouter.ai/api/v1/chat/completions" {
		t.Fatalf("%s %s", p.ID(), p.Endpoint())
	}
}

func TestCacheUsageFields(t *testing.T) {
	cases := []struct {
		name, usage string
		want        provider.Usage
	}{
		{"details", `{"prompt_tokens":100,"completion_tokens":4,"prompt_tokens_details":{"cached_tokens":60,"cache_write_tokens":30}}`,
			provider.Usage{InputTokens: 100, OutputTokens: 4, CacheReadTokens: 60, CacheWriteTokens: 30}},
		{"hit tokens", `{"prompt_tokens":100,"completion_tokens":4,"prompt_cache_hit_tokens":70}`,
			provider.Usage{InputTokens: 100, OutputTokens: 4, CacheReadTokens: 70}},
		{"top level", `{"prompt_tokens":100,"completion_tokens":4,"cached_tokens":10,"cache_creation_input_tokens":5}`,
			provider.Usage{InputTokens: 100, OutputTokens: 4, CacheReadTokens: 10, CacheWriteTokens: 5}},
		{"none", `{"prompt_tokens":100,"completion_tokens":4}`,
			provider.Usage{InputTokens: 100, OutputTokens: 4}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sse(w, `{"choices":[{"delta":{"content":"x"},"finish_reason":"stop"}]}`, `{"choices":[],"usage":`+c.usage+`}`, `[DONE]`)
			}))
			defer srv.Close()
			p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }})
			parts, err := collect(t, p, provider.Request{Model: "m", Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}})
			if err != nil {
				t.Fatal(err)
			}
			w := c.want
			want := []provider.Part{provider.TextDelta{Text: "x"}, w, provider.Finish{Reason: provider.FinishStop,
				InputTokens: w.InputTokens, OutputTokens: w.OutputTokens, CacheReadTokens: w.CacheReadTokens, CacheWriteTokens: w.CacheWriteTokens}}
			if fmt.Sprintf("%#v", parts) != fmt.Sprintf("%#v", want) {
				t.Fatalf("parts\n got %#v\nwant %#v", parts, want)
			}
		})
	}
}
