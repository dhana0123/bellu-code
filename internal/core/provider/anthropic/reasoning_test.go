package anthropic

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

func thinkingOf(t *testing.T, b map[string]any) map[string]any {
	t.Helper()
	th, ok := b["thinking"].(map[string]any)
	if !ok {
		t.Fatalf("thinking = %#v", b["thinking"])
	}
	return th
}

func TestBuildBodyEffortMapping(t *testing.T) {
	cases := []struct {
		e      provider.Effort
		maxOut int
		want   int // 0 means no thinking key
	}{
		{provider.EffortLow, 32000, 2048},
		{provider.EffortMedium, 32000, 8192},
		{provider.EffortHigh, 32000, 24576},
		{provider.EffortHigh, 8192, 8191},
		{provider.EffortLow, 1025, 1024},
		{provider.EffortHigh, 1024, 0},
		{provider.EffortHigh, 0, 24576}, // DefaultMaxTokens 32000
		{provider.EffortOff, 32000, 0},
		{provider.EffortNone, 32000, 0},
	}
	for _, c := range cases {
		b := New(Config{}).buildBody(provider.Request{Model: "m", MaxOut: c.maxOut, Reasoning: c.e})
		if c.want == 0 {
			if _, ok := b["thinking"]; ok {
				t.Errorf("effort %q max %d: thinking = %v, want none", c.e, c.maxOut, b["thinking"])
			}
			continue
		}
		want := map[string]any{"type": "enabled", "budget_tokens": c.want}
		if got := thinkingOf(t, b); !reflect.DeepEqual(got, want) {
			t.Errorf("effort %q max %d: thinking = %v, want %v", c.e, c.maxOut, got, want)
		}
	}
}

// The mapped effort replaces a same-named thinking key from cfg.Options and
// req.Options and leaves other option keys alone (Req 3.10).
func TestBuildBodyEffortOverridesOptions(t *testing.T) {
	p := New(Config{Options: map[string]any{"thinking": map[string]any{"type": "disabled"}, "top_k": 5}})
	b := p.buildBody(provider.Request{
		Model: "m", MaxOut: 16000, Reasoning: provider.EffortMedium,
		Options: map[string]any{"thinking": map[string]any{"type": "enabled", "budgetTokens": 30000}, "temperature": 0.5},
	})
	if got := thinkingOf(t, b); !reflect.DeepEqual(got, map[string]any{"type": "enabled", "budget_tokens": 8192}) {
		t.Errorf("thinking = %v", got)
	}
	if b["top_k"] != 5 || b["temperature"] != 0.5 {
		t.Errorf("non-reasoning options changed: %v", b)
	}
}

func TestReasoningSentOnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"thinking not supported"}}`)
	}))
	defer srv.Close()
	cases := []struct {
		e      provider.Effort
		maxOut int
		want   bool
	}{
		{provider.EffortHigh, 16000, true},
		{provider.EffortLow, 1024, false}, // budget omitted (Req 3.4)
		{provider.EffortOff, 16000, false},
		{provider.EffortNone, 16000, false},
	}
	for _, c := range cases {
		_, err := collect(t, New(Config{BaseURL: srv.URL}), provider.Request{Model: "m", MaxOut: c.maxOut, Reasoning: c.e})
		pe, ok := err.(*provider.Error)
		if !ok || pe.Kind != provider.KindInvalidRequest {
			t.Fatalf("effort %q: err = %#v", c.e, err)
		}
		if pe.ReasoningSent != c.want {
			t.Errorf("effort %q max %d: ReasoningSent = %v, want %v", c.e, c.maxOut, pe.ReasoningSent, c.want)
		}
	}
}

func TestReasoningSentOnStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "data: {\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"bad thinking\"}}\n\n")
	}))
	defer srv.Close()
	_, err := collect(t, New(Config{BaseURL: srv.URL}), provider.Request{Model: "m", Reasoning: provider.EffortLow})
	pe, ok := err.(*provider.Error)
	if !ok || !pe.ReasoningSent {
		t.Fatalf("err = %#v", err)
	}
}
