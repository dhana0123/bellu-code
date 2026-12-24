package openaicompat_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

// reasoningServer records the request body and answers with reply.
func reasoningServer(t *testing.T, body *map[string]any, reply func(w http.ResponseWriter)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*body = nil
		_ = json.Unmarshal(b, body)
		reply(w)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func okReply(w http.ResponseWriter) {
	sse(w, `{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, `[DONE]`)
}

// Req 3.6, 3.10: the effort is sent as reasoning_effort, replacing the same
// key from cfg.Options and req.Options, and other options stay as they are.
func TestReasoningEffortMerged(t *testing.T) {
	var body map[string]any
	srv := reasoningServer(t, &body, okReply)
	p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL,
		Options: map[string]any{"reasoning_effort": "minimal", "top_p": 0.5}})
	for _, e := range []provider.Effort{provider.EffortLow, provider.EffortMedium, provider.EffortHigh} {
		_, err := collect(t, p, provider.Request{Model: "m", Reasoning: e,
			Options:  map[string]any{"reasoning_effort": "low", "seed": 7},
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}})
		if err != nil {
			t.Fatal(err)
		}
		if body["reasoning_effort"] != string(e) || body["top_p"] != 0.5 || body["seed"] != float64(7) {
			t.Fatalf("effort %s: body %v", e, body)
		}
	}
}

// Without an active effort the body keeps the option sources as they are.
func TestReasoningOffLeavesOptions(t *testing.T) {
	var body map[string]any
	srv := reasoningServer(t, &body, okReply)
	for _, e := range []provider.Effort{provider.EffortNone, provider.EffortOff} {
		p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL})
		if _, err := collect(t, p, provider.Request{Model: "m", Reasoning: e,
			Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}}); err != nil {
			t.Fatal(err)
		}
		if _, ok := body["reasoning_effort"]; ok {
			t.Fatalf("effort %q: unexpected reasoning_effort in %v", e, body)
		}
		p = openaicompat.New(openaicompat.Config{BaseURL: srv.URL, Options: map[string]any{"reasoning_effort": "minimal"}})
		if _, err := collect(t, p, provider.Request{Model: "m", Reasoning: e}); err != nil {
			t.Fatal(err)
		}
		if body["reasoning_effort"] != "minimal" {
			t.Fatalf("effort %q: cfg option lost: %v", e, body)
		}
	}
}

// Req 4.1: errors of a request whose body carried mapped reasoning options
// have ReasoningSent; others do not, even when reasoning_effort came from
// cfg.Options.
func TestReasoningSentOnErrors(t *testing.T) {
	var body map[string]any
	replies := map[string]func(w http.ResponseWriter){
		"status": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"reasoning_effort not supported"}}`)
		},
		"stream": func(w http.ResponseWriter) {
			sse(w, `{"error":{"message":"bad","code":400}}`)
		},
		"dropped": func(w http.ResponseWriter) {
			sse(w, `{"choices":[{"delta":{"content":"x"}}]}`)
		},
	}
	for name, reply := range replies {
		srv := reasoningServer(t, &body, reply)
		p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL, Options: map[string]any{"reasoning_effort": "low"}})
		for _, tc := range []struct {
			effort provider.Effort
			want   bool
		}{{provider.EffortHigh, true}, {provider.EffortOff, false}, {provider.EffortNone, false}} {
			_, err := collect(t, p, provider.Request{Model: "m", Reasoning: tc.effort})
			var pe *provider.Error
			if !errors.As(err, &pe) {
				t.Fatalf("%s/%q: want *provider.Error, got %v", name, tc.effort, err)
			}
			if pe.ReasoningSent != tc.want {
				t.Fatalf("%s/%q: ReasoningSent = %v, want %v (%v)", name, tc.effort, pe.ReasoningSent, tc.want, pe)
			}
		}
	}
}

func userReq(e provider.Effort, info *provider.ModelInfo, maxOut int) provider.Request {
	return provider.Request{Model: "m", Reasoning: e, Info: info, MaxOut: maxOut,
		Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}}
}

// Req 4.13: the DeepSeek package sends reasoning_effort and thinking.
func TestVariantDeepSeekPackage(t *testing.T) {
	var body map[string]any
	srv := reasoningServer(t, &body, okReply)
	p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL})
	info := &provider.ModelInfo{Package: "@opencode/ai/providers/deepseek", ID: "deepseek-reasoner", Reasoning: true}
	if _, err := collect(t, p, userReq(provider.EffortHigh, info, 0)); err != nil {
		t.Fatal(err)
	}
	th, _ := body["thinking"].(map[string]any)
	if body["reasoning_effort"] != "high" || th["type"] != "enabled" {
		t.Fatalf("body %v", body)
	}
}

// Req 4.14: OpenRouter sends reasoning{effort}.
func TestVariantOpenRouterReasoning(t *testing.T) {
	var body map[string]any
	srv := reasoningServer(t, &body, okReply)
	p := openaicompat.New(openaicompat.Config{ID: "openrouter", BaseURL: srv.URL})
	if _, err := collect(t, p, userReq(provider.EffortHigh, nil, 0)); err != nil {
		t.Fatal(err)
	}
	r, _ := body["reasoning"].(map[string]any)
	if r["effort"] != "high" {
		t.Fatalf("body %v", body)
	}
	if _, ok := body["reasoning_effort"]; ok {
		t.Fatalf("body %v", body)
	}
}

// Req 4.15, 4.16: MaxTokensField picks the one field; default max_tokens.
func TestMaxTokensField(t *testing.T) {
	var body map[string]any
	srv := reasoningServer(t, &body, okReply)
	p := openaicompat.New(openaicompat.Config{BaseURL: srv.URL})
	info := &provider.ModelInfo{ID: "m", MaxTokensField: "max_completion_tokens"}
	if _, err := collect(t, p, userReq(provider.EffortNone, info, 100)); err != nil {
		t.Fatal(err)
	}
	if body["max_completion_tokens"] != float64(100) {
		t.Fatalf("body %v", body)
	}
	if _, ok := body["max_tokens"]; ok {
		t.Fatalf("max_tokens present: %v", body)
	}
	if _, err := collect(t, p, userReq(provider.EffortNone, nil, 100)); err != nil {
		t.Fatal(err)
	}
	if body["max_tokens"] != float64(100) {
		t.Fatalf("body %v", body)
	}
	if _, ok := body["max_completion_tokens"]; ok {
		t.Fatalf("body %v", body)
	}
}
