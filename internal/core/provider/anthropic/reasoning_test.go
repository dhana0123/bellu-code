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
	// Claude 4.5 (manual thinking): only high and max exist; low clamps to high.
	cases := []struct {
		e      provider.Effort
		maxOut int
		want   int // 0 means no thinking key
	}{
		{provider.EffortLow, 32000, 16000},
		{provider.EffortHigh, 32000, 16000},
		{provider.EffortMax, 32000, 31999},
		{provider.EffortHigh, 8192, 4096},
		{provider.EffortLow, 1025, 1024},
		{provider.EffortHigh, 0, 16000}, // DefaultMaxTokens 32000
		{provider.EffortOff, 32000, 0},
		{provider.EffortNone, 32000, 0},
	}
	for _, c := range cases {
		b := New(Config{}).buildBody(provider.Request{Model: "claude-sonnet-4-5", MaxOut: c.maxOut, Reasoning: c.e})
		if c.want == 0 {
			if _, ok := b["thinking"]; ok {
				t.Errorf("effort %q max %d: thinking = %v, want none", c.e, c.maxOut, b["thinking"])
			}
			continue
		}
		want := map[string]any{"type": "enabled", "budget_tokens": c.want}
		got := thinkingOf(t, b)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("effort %q max %d: thinking = %v, want %v", c.e, c.maxOut, got, want)
		}
		if _, ok := b["output_config"]; ok {
			t.Errorf("effort %q: unexpected output_config %v", c.e, b["output_config"])
		}
	}
}

func TestBuildBodyClaude46Adaptive(t *testing.T) {
	b := New(Config{}).buildBody(provider.Request{Model: "claude-sonnet-4-6", MaxOut: 32000, Reasoning: provider.EffortHigh})
	want := map[string]any{"type": "adaptive", "display": "summarized"}
	if got := thinkingOf(t, b); !reflect.DeepEqual(got, want) {
		t.Errorf("thinking = %v, want %v", got, want)
	}
	if got := b["output_config"]; !reflect.DeepEqual(got, map[string]any{"effort": "high"}) {
		t.Errorf("output_config = %v", got)
	}
}

func TestBuildBodyOpus45(t *testing.T) {
	b := New(Config{}).buildBody(provider.Request{Model: "claude-opus-4-5", MaxOut: 32000, Reasoning: provider.EffortMedium})
	if got := thinkingOf(t, b); !reflect.DeepEqual(got, map[string]any{"type": "enabled", "budget_tokens": 16000}) {
		t.Errorf("thinking = %v", got)
	}
	if got := b["output_config"]; !reflect.DeepEqual(got, map[string]any{"effort": "medium"}) {
		t.Errorf("output_config = %v", got)
	}
}

// A caller output_config keeps its other keys; the effort key wins.
func TestBuildBodyOutputConfigMerge(t *testing.T) {
	format := map[string]any{"type": "json_schema"}
	b := New(Config{}).buildBody(provider.Request{
		Model: "claude-sonnet-4-6", MaxOut: 32000, Reasoning: provider.EffortHigh,
		Options: map[string]any{"output_config": map[string]any{"format": format, "effort": "low"}},
	})
	want := map[string]any{"format": format, "effort": "high"}
	if got := b["output_config"]; !reflect.DeepEqual(got, want) {
		t.Errorf("output_config = %v, want %v", got, want)
	}
	// Without an effort the caller value passes through untouched.
	b = New(Config{}).buildBody(provider.Request{
		Model: "claude-sonnet-4-6", MaxOut: 32000,
		Options: map[string]any{"output_config": map[string]any{"format": format}},
	})
	if got := b["output_config"]; !reflect.DeepEqual(got, map[string]any{"format": format}) {
		t.Errorf("output_config = %v", got)
	}
	if _, ok := b["thinking"]; ok {
		t.Errorf("thinking sent without effort: %v", b["thinking"])
	}
}

// The mapped effort replaces a same-named thinking key from cfg.Options and
// req.Options and leaves other option keys alone (Req 3.10).
func TestBuildBodyEffortOverridesOptions(t *testing.T) {
	p := New(Config{Options: map[string]any{"thinking": map[string]any{"type": "disabled"}, "top_k": 5}})
	b := p.buildBody(provider.Request{
		Model: "claude-sonnet-4-5", MaxOut: 16000, Reasoning: provider.EffortHigh,
		Options: map[string]any{"thinking": map[string]any{"type": "enabled", "budgetTokens": 30000}, "temperature": 0.5},
	})
	if got := thinkingOf(t, b); !reflect.DeepEqual(got, map[string]any{"type": "enabled", "budget_tokens": 8000}) {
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
		{provider.EffortLow, 1024, false}, // no room for a budget (Req 3.4)
		{provider.EffortOff, 16000, false},
		{provider.EffortNone, 16000, false},
	}
	for _, c := range cases {
		_, err := collect(t, New(Config{BaseURL: srv.URL}), provider.Request{Model: "claude-sonnet-4-5", MaxOut: c.maxOut, Reasoning: c.e})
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
