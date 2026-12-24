package google

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

const sse = `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"thinking","thought":true}]}}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":0,"thoughtsTokenCount":3}}

data: {"candidates":[{"content":{"role":"model","parts":[{"text":"Hel"},{"text":"lo"}]}}]}

data: {"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"read","args":{"path":"a.go"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"toolUsePromptTokenCount":2,"candidatesTokenCount":7,"thoughtsTokenCount":3}}

`

func TestStreamAndRequestShape(t *testing.T) {
	var body map[string]any
	var hdr http.Header
	var path, rawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr, path, rawQuery = r.Header, r.URL.Path, r.URL.RawQuery
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer srv.Close()

	p := New(Config{BaseURL: srv.URL, APIKey: func() string { return "k" }})
	req := provider.Request{
		Model:  "gemini-3-pro",
		System: []string{"be brief"},
		MaxOut: 1000,
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "hi"},
			{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{
				{ID: "c1", Name: "read", Arguments: []byte(`{"path":"x"}`)},
				{ID: "c2", Name: "ls", Arguments: []byte(`{}`)},
			}},
			{Role: provider.RoleToolResult, ToolCallID: "c1", Text: "one"},
			{Role: provider.RoleToolResult, ToolCallID: "c2", Text: "two"},
		},
		Tools:   []provider.ToolSpec{{Name: "read", Description: "d", Schema: map[string]any{"type": "object"}}},
		Options: map[string]any{"thinkingConfig": map[string]any{"thinkingBudget": 5000}},
	}
	var parts []provider.Part
	for part, err := range p.Stream(context.Background(), req) {
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, part)
	}

	if path != "/models/gemini-3-pro:streamGenerateContent" || rawQuery != "alt=sse" {
		t.Fatalf("url %s?%s", path, rawQuery)
	}
	if hdr.Get("x-goog-api-key") != "k" {
		t.Fatal("missing api key header")
	}
	contents := body["contents"].([]any)
	if len(contents) != 3 {
		t.Fatalf("contents = %d, want 3 (tool results share one turn)", len(contents))
	}
	last := contents[2].(map[string]any)
	if last["role"] != "user" || len(last["parts"].([]any)) != 2 {
		t.Fatalf("last turn = %v", last)
	}
	fr := last["parts"].([]any)[0].(map[string]any)["functionResponse"].(map[string]any)
	if fr["name"] != "read" || fr["id"] != "c1" {
		t.Fatalf("functionResponse = %v", fr)
	}
	model := contents[1].(map[string]any)["parts"].([]any)
	if model[0].(map[string]any)["thoughtSignature"] != SkipThoughtSignature {
		t.Fatal("first call missing skip signature")
	}
	if _, ok := model[1].(map[string]any)["thoughtSignature"]; ok {
		t.Fatal("second call must be unsigned")
	}
	gc := body["generationConfig"].(map[string]any)
	tcfg := gc["thinkingConfig"].(map[string]any)
	if gc["maxOutputTokens"].(float64) != 1000 || tcfg["thinkingBudget"].(float64) != 999 || tcfg["includeThoughts"] != true {
		t.Fatalf("generationConfig = %v", gc)
	}
	if body["systemInstruction"] == nil || body["tools"] == nil {
		t.Fatal("missing system or tools")
	}

	var text string
	var reasoning string
	var tc *provider.ToolCall
	var fin provider.Finish
	for _, part := range parts {
		switch v := part.(type) {
		case provider.TextDelta:
			text += v.Text
		case provider.ReasoningDelta:
			reasoning += v.Text
		case provider.ToolCall:
			tc = &v
		case provider.Finish:
			fin = v
		}
	}
	if text != "Hello" || reasoning != "thinking" {
		t.Fatalf("text %q reasoning %q", text, reasoning)
	}
	if tc == nil || tc.Name != "read" || tc.ID == "" || string(tc.Arguments) != `{"path":"a.go"}` {
		t.Fatalf("tool call %+v", tc)
	}
	if fin.Reason != provider.FinishToolCalls || fin.InputTokens != 12 || fin.OutputTokens != 10 {
		t.Fatalf("finish %+v", fin)
	}
	if _, ok := parts[len(parts)-1].(provider.Finish); !ok {
		t.Fatal("Finish must be last")
	}
}

func TestLegacyModelOmitsCallIDs(t *testing.T) {
	p := New(Config{})
	b := p.buildBody(provider.Request{Model: "gemini-2.5-flash", Messages: []provider.Message{
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "c1", Name: "n"}}},
	}})
	raw, _ := json.Marshal(b)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	fc := m["contents"].([]any)[0].(map[string]any)["parts"].([]any)[0].(map[string]any)["functionCall"].(map[string]any)
	if _, ok := fc["id"]; ok {
		t.Fatal("gemini-2.5 must not receive function call ids")
	}
}

func TestHTTPErrorAndDrop(t *testing.T) {
	status := http.StatusTooManyRequests
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != 200 {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED"}}`)
			return
		}
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"x\"}]}}]}\n\n")
	}))
	defer srv.Close()
	p := New(Config{BaseURL: srv.URL})
	for _, want := range []provider.ErrKind{provider.KindRateLimit, provider.KindDropped} {
		var got error
		for _, err := range p.Stream(context.Background(), provider.Request{Model: "m"}) {
			if err != nil {
				got = err
			}
		}
		pe, ok := got.(*provider.Error)
		if !ok || pe.Kind != want {
			t.Fatalf("got %v, want kind %s", got, want)
		}
		status = 200
	}
}

func streamUsage(t *testing.T, usage string) provider.Finish {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[{"text":"x"}]},"finishReason":"STOP"}],"usageMetadata":`+usage+"}\n\n")
	}))
	defer srv.Close()
	p := New(Config{BaseURL: srv.URL})
	var fin provider.Finish
	for part, err := range p.Stream(context.Background(), provider.Request{Model: "m"}) {
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := part.(provider.Finish); ok {
			fin = f
		}
	}
	return fin
}

// InputTokens stays the total (Bellu contract); cache reads are reported alongside.
func TestCachedContentTokenCountMapsToCacheRead(t *testing.T) {
	f := streamUsage(t, `{"promptTokenCount":100,"cachedContentTokenCount":40,"candidatesTokenCount":5}`)
	if f.InputTokens != 100 || f.CacheReadTokens != 40 || f.OutputTokens != 5 {
		t.Fatalf("got %+v", f)
	}
}

func TestMissingCachedContentTokenCountIsZero(t *testing.T) {
	f := streamUsage(t, `{"promptTokenCount":100,"candidatesTokenCount":5}`)
	if f.InputTokens != 100 || f.CacheReadTokens != 0 {
		t.Fatalf("got %+v", f)
	}
}
