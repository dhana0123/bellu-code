package google

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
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

func budgetInfo() *provider.ModelInfo {
	return &provider.ModelInfo{Package: variant.PkgGoogle, ID: "gemini-2.5-flash", Reasoning: true,
		OutputLimit: 65536, Supports: []provider.Support{{Type: provider.SupportBudget}}}
}

func toggleInfo() *provider.ModelInfo {
	return &provider.ModelInfo{Package: variant.PkgGoogle, ID: "gemini-2.5-flash", Reasoning: true,
		Supports: []provider.Support{{Type: provider.SupportToggle}}}
}

func TestReasoningEffortThinkingConfig(t *testing.T) {
	cases := []struct {
		name   string
		model  string
		info   *provider.ModelInfo
		effort provider.Effort
		maxOut int
		want   map[string]any // generationConfig.thinkingConfig, nil = absent
	}{
		{"gemini 3 high", "gemini-3-pro", nil, provider.EffortHigh, 0, map[string]any{"includeThoughts": true, "thinkingLevel": "high"}},
		{"toggle off", "gemini-2.5-flash", toggleInfo(), provider.EffortOff, 4096, map[string]any{"includeThoughts": false, "thinkingBudget": 0}},
		{"toggle on", "gemini-2.5-flash", toggleInfo(), provider.EffortMedium, 4096, map[string]any{"includeThoughts": true, "thinkingBudget": -1}},
		{"budget high fitted below maxOut", "gemini-2.5-flash", budgetInfo(), provider.EffortHigh, 4096, map[string]any{"includeThoughts": true, "thinkingBudget": 4095}},
		{"budget unfitted without maxOut", "gemini-2.5-flash", budgetInfo(), provider.EffortHigh, 0, map[string]any{"includeThoughts": true, "thinkingBudget": 32768}},
		{"none", "gemini-2.5-flash", toggleInfo(), provider.EffortNone, 4096, nil},
		{"empty", "gemini-2.5-flash", toggleInfo(), "", 4096, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := reasoningReq(c.effort, c.maxOut, nil)
			req.Model, req.Info = c.model, c.info
			body, sent := New(Config{}).buildBodyReasoning(req)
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

func TestToolSchemaNormalizedInRequest(t *testing.T) {
	req := provider.Request{Model: "gemini-2.5-flash", Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}},
		Tools: []provider.ToolSpec{{Name: "t", Schema: map[string]any{
			"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string"}},
			"required": []any{"a", "ghost"}}}}}
	body := New(Config{}).buildBody(req)
	decl := body["tools"].([]map[string]any)[0]["functionDeclarations"].([]map[string]any)[0]
	got, _ := json.Marshal(decl["parametersJsonSchema"])
	if strings.Contains(string(got), "ghost") {
		t.Fatalf("dangling required kept: %s", got)
	}
}

// The mapped thinkingConfig replaces a same-named user option; other options stay.
func TestReasoningEffortReplacesUserThinkingConfig(t *testing.T) {
	opts := map[string]any{"thinkingConfig": map[string]any{"thinkingBudget": 2048}, "temperature": 0.5}
	r := reasoningReq(provider.EffortMedium, 0, opts)
	r.Info = budgetInfo()
	body, sent := New(Config{}).buildBodyReasoning(r)
	if !sent {
		t.Fatal("sent = false")
	}
	want := map[string]any{"includeThoughts": true, "thinkingBudget": 32768}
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
