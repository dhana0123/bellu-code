package openai_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
)

// captureBody runs one request against a server that answers with status
// (an SSE completion when 200) and returns the sent body and the error.
func captureBody(t *testing.T, cfg openai.Config, req provider.Request, status int) (map[string]any, error) {
	t.Helper()
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		if status != 200 {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"error":{"message":"bad reasoning"}}`)
			return
		}
		sse(w, `{"type":"response.completed","response":{"output":[]}}`)
	}))
	defer srv.Close()
	cfg.BaseURL = srv.URL
	_, err := collect(openai.New(cfg), req)
	return body, err
}

func TestReasoningEffortMapped(t *testing.T) {
	for _, e := range []provider.Effort{provider.EffortMinimal, provider.EffortLow, provider.EffortMedium, provider.EffortHigh, provider.EffortXHigh} {
		body, err := captureBody(t, openai.Config{}, provider.Request{Model: "gpt-5", Reasoning: e}, 200)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"effort": string(e), "summary": "auto"}
		if !reflect.DeepEqual(body["reasoning"], want) {
			t.Fatalf("effort %q: reasoning = %#v", e, body["reasoning"])
		}
		if !reflect.DeepEqual(body["include"], []any{"reasoning.encrypted_content"}) {
			t.Fatalf("effort %q: include = %#v", e, body["include"])
		}
	}
}

func TestReasoningNoReasoningEffort(t *testing.T) {
	for _, e := range []provider.Effort{provider.EffortNoReasoning, provider.EffortOff} {
		body, err := captureBody(t, openai.Config{}, provider.Request{Model: "gpt-5", Reasoning: e}, 200)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := body["reasoning"].(map[string]any)
		if r["effort"] != "none" {
			t.Fatalf("effort %q: reasoning = %#v", e, body["reasoning"])
		}
	}
}

func TestReasoningEffortReplacesFoldedOptions(t *testing.T) {
	cfg := openai.Config{Options: map[string]any{"reasoning_effort": "minimal", "reasoning": map[string]any{"generate_summary": "x"}}}
	req := provider.Request{Model: "m", Reasoning: provider.EffortHigh, Options: map[string]any{"reasoning_summary": "detailed", "temperature": 0.5}}
	body, err := captureBody(t, cfg, req, 200)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"effort": "high", "summary": "auto", "generate_summary": "x"}; !reflect.DeepEqual(body["reasoning"], want) {
		t.Fatalf("reasoning = %#v", body["reasoning"])
	}
	if _, ok := body["reasoning_effort"]; ok {
		t.Fatalf("reasoning_effort left in body: %v", body)
	}
	if body["temperature"] != 0.5 {
		t.Fatalf("temperature = %v", body["temperature"])
	}
}

func TestReasoningOffKeepsFoldedOptions(t *testing.T) {
	for _, e := range []provider.Effort{provider.EffortNone} {
		req := provider.Request{Model: "m", Reasoning: e, Options: map[string]any{"reasoning_effort": "low"}}
		body, err := captureBody(t, openai.Config{}, req, 200)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[string]any{"effort": "low"}; !reflect.DeepEqual(body["reasoning"], want) {
			t.Fatalf("effort %q: reasoning = %#v", e, body["reasoning"])
		}
		body, _ = captureBody(t, openai.Config{}, provider.Request{Model: "m", Reasoning: e}, 200)
		if _, ok := body["reasoning"]; ok {
			t.Fatalf("effort %q: unexpected reasoning %#v", e, body["reasoning"])
		}
	}
}

func TestReasoningSentOnError(t *testing.T) {
	cases := []struct {
		name   string
		effort provider.Effort
		opts   map[string]any
		want   bool
	}{
		{"active effort", provider.EffortMedium, nil, true},
		{"off sends none variant", provider.EffortOff, nil, true},
		{"no effort", provider.EffortNone, nil, false},
		// Options the user set are not mapped reasoning options.
		{"user options only", provider.EffortNone, map[string]any{"reasoning_effort": "high"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := captureBody(t, openai.Config{}, provider.Request{Model: "m", Reasoning: c.effort, Options: c.opts}, 400)
			var pe *provider.Error
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v", err)
			}
			if pe.Kind != provider.KindInvalidRequest || pe.ReasoningSent != c.want {
				t.Fatalf("kind=%s ReasoningSent=%v, want %v", pe.Kind, pe.ReasoningSent, c.want)
			}
		})
	}
}

func TestReasoningSentOnStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `{"type":"response.failed","response":{"error":{"code":"invalid_request_error","message":"no"}}}`)
	}))
	defer srv.Close()
	_, err := collect(openai.New(openai.Config{BaseURL: srv.URL}), provider.Request{Model: "m", Reasoning: provider.EffortLow})
	var pe *provider.Error
	if !errors.As(err, &pe) || !pe.ReasoningSent {
		t.Fatalf("err = %#v", err)
	}
}
