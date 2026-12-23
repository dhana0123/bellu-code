package google

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func reasoningReq(e provider.Effort, maxOut int, opts map[string]any) provider.Request {
	return provider.Request{
		Model:     "gemini-2.5-flash",
		Messages:  []provider.Message{{Role: provider.RoleUser, Text: "hi"}},
		MaxOut:    maxOut,
		Options:   opts,
		Reasoning: e,
	}
}

func TestReasoningEffortThinkingConfig(t *testing.T) {
	cases := []struct {
		name   string
		effort provider.Effort
		maxOut int
		want   map[string]any // generationConfig.thinkingConfig, nil = absent
	}{
		{"low", provider.EffortLow, 0, map[string]any{"includeThoughts": true, "thinkingBudget": 1024}},
		{"medium", provider.EffortMedium, 0, map[string]any{"includeThoughts": true, "thinkingBudget": 8192}},
		{"high", provider.EffortHigh, 0, map[string]any{"includeThoughts": true, "thinkingBudget": 24576}},
		{"high clamped below maxOut", provider.EffortHigh, 4096, map[string]any{"includeThoughts": true, "thinkingBudget": 4095}},
		{"tiny maxOut floors at 512", provider.EffortLow, 100, map[string]any{"includeThoughts": true, "thinkingBudget": 512}},
		{"off", provider.EffortOff, 4096, nil},
		{"empty", "", 4096, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body, sent := New(Config{}).buildBodyReasoning(reasoningReq(c.effort, c.maxOut, nil))
			if sent != (c.want != nil) {
				t.Fatalf("sent = %v, want %v", sent, c.want != nil)
			}
			if _, top := body["thinkingConfig"]; top {
				t.Fatalf("thinkingConfig left at top level: %v", body)
			}
			gen, _ := body["generationConfig"].(map[string]any)
			got, _ := gen["thinkingConfig"].(map[string]any)
			if c.want == nil {
				if got != nil {
					t.Fatalf("unexpected thinkingConfig %v", got)
				}
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("thinkingConfig = %v, want %v", got, c.want)
			}
			if c.maxOut > 0 && gen["maxOutputTokens"] != c.maxOut {
				t.Fatalf("maxOutputTokens = %v", gen["maxOutputTokens"])
			}
		})
	}
}

// The mapped thinkingConfig replaces a same-named user option; other options stay.
func TestReasoningEffortReplacesUserThinkingConfig(t *testing.T) {
	opts := map[string]any{"thinkingConfig": map[string]any{"thinkingBudget": 2048}, "temperature": 0.5}
	body, sent := New(Config{}).buildBodyReasoning(reasoningReq(provider.EffortMedium, 0, opts))
	if !sent {
		t.Fatal("sent = false")
	}
	want := map[string]any{"includeThoughts": true, "thinkingBudget": 8192}
	if got := body["generationConfig"].(map[string]any)["thinkingConfig"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("thinkingConfig = %v, want %v", got, want)
	}
	if body["temperature"] != 0.5 {
		t.Fatalf("temperature = %v", body["temperature"])
	}
}

// With no effort the body equals the plain buildBody output.
func TestReasoningEmptyMatchesBuildBody(t *testing.T) {
	p := New(Config{})
	req := reasoningReq("", 4096, map[string]any{"thinkingConfig": map[string]any{"thinkingBudget": 2048}})
	a, sent := p.buildBodyReasoning(req)
	if sent {
		t.Fatal("sent = true with no effort")
	}
	if b := p.buildBody(req); !reflect.DeepEqual(a, b) {
		t.Fatalf("bodies differ:\n%v\n%v", a, b)
	}
}

func streamErr(t *testing.T, e provider.Effort, handler http.HandlerFunc) *provider.Error {
	t.Helper()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	p := New(Config{BaseURL: srv.URL})
	for _, err := range p.Stream(context.Background(), reasoningReq(e, 0, nil)) {
		if err != nil {
			var pe *provider.Error
			if !errors.As(err, &pe) {
				t.Fatalf("not a *provider.Error: %v", err)
			}
			return pe
		}
	}
	t.Fatal("no error")
	return nil
}

func TestReasoningSentOnErrors(t *testing.T) {
	status400 := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":400,"message":"thinking not supported","status":"INVALID_ARGUMENT"}}`)
	}
	inStream := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"error\":{\"code\":400,\"message\":\"bad\"}}\n\n")
	}
	for name, h := range map[string]http.HandlerFunc{"status": status400, "stream": inStream} {
		t.Run(name, func(t *testing.T) {
			if pe := streamErr(t, provider.EffortHigh, h); !pe.ReasoningSent || pe.Kind != provider.KindInvalidRequest {
				t.Fatalf("with effort: ReasoningSent=%v Kind=%v", pe.ReasoningSent, pe.Kind)
			}
			if pe := streamErr(t, "", h); pe.ReasoningSent {
				t.Fatal("without effort: ReasoningSent = true")
			}
		})
	}
}
