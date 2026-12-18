package openai_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

type m = map[string]any

// wire encodes s as Responses SSE. beforeFinish stops before response.completed.
func wire(s streamprop.Script) (full, beforeFinish string) {
	var b strings.Builder
	f := func(v m) { b.WriteString(streamprop.Frame(v)) }
	f(m{"type": "response.created", "response": m{}})
	for i, it := range s.Items {
		id := "item_" + strconv.Itoa(i)
		switch it.Kind {
		case streamprop.Text:
			f(m{"type": "response.output_item.added", "output_index": i, "item": m{"type": "message", "id": id}})
			for _, c := range it.Chunks {
				f(m{"type": "response.output_text.delta", "item_id": id, "delta": c})
			}
		case streamprop.Reasoning:
			f(m{"type": "response.output_item.added", "output_index": i, "item": m{"type": "reasoning", "id": id}})
			for _, c := range it.Chunks {
				f(m{"type": "response.reasoning_summary_text.delta", "item_id": id, "delta": c})
			}
		case streamprop.Tool:
			f(m{"type": "response.output_item.added", "output_index": i, "item": m{
				"type": "function_call", "id": id, "call_id": it.ID, "name": it.Name, "arguments": ""}})
			for _, fr := range it.Frags {
				f(m{"type": "response.function_call_arguments.delta", "item_id": id, "delta": fr})
			}
			f(m{"type": "response.output_item.done", "output_index": i, "item": m{
				"type": "function_call", "id": id, "call_id": it.ID, "name": it.Name, "arguments": string(it.Args)}})
		}
	}
	beforeFinish = b.String()
	f(m{"type": "response.completed", "response": m{
		"output": []any{}, "usage": m{"input_tokens": s.In, "output_tokens": s.Out}}})
	return b.String(), beforeFinish
}

func serve(t testing.TB, body *atomic.Value) provider.Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body.Load().(string))
	}))
	t.Cleanup(srv.Close)
	return openai.New(openai.Config{BaseURL: srv.URL, APIKey: func() string { return "k" }, IdleTimeout: 5 * time.Second})
}

func run(p provider.Provider) ([]provider.Part, error) {
	return streamprop.Collect(p.Stream(context.Background(), provider.Request{Model: "m"}))
}

// Feature: bellu-code-clean-rebuild, Property 16: Provider streams keep order
// **Validates: Requirements 7.2**
func TestPropStreamOrder(t *testing.T) {
	var body atomic.Value
	p := serve(t, &body)
	rapid.Check(t, func(t *rapid.T) {
		s := streamprop.Gen(false).Draw(t, "script")
		full, _ := wire(s)
		body.Store(full)
		parts, err := run(p)
		streamprop.Check(t, s, parts, err)
		streamprop.CheckStreamsToolInput(t, s, parts)
	})
}

// Feature: bellu-code-clean-rebuild, Property 16: Provider streams keep order
// **Validates: Requirements 7.2**
func TestPropTruncatedStreamHasNoFinish(t *testing.T) {
	var body atomic.Value
	p := serve(t, &body)
	rapid.Check(t, func(t *rapid.T) {
		s := streamprop.Gen(false).Draw(t, "script")
		_, cut := wire(s)
		body.Store(cut)
		parts, err := run(p)
		streamprop.CheckTruncated(t, parts, err)
	})
}

func TestStreamFixtureOrder(t *testing.T) {
	raw, err := os.ReadFile("testdata/responses.sse")
	if err != nil {
		t.Fatal(err)
	}
	var body atomic.Value
	body.Store(string(raw))
	parts, err := run(serve(t, &body))
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.Part{
		provider.ReasoningDelta{Text: "plan it"},
		provider.TextDelta{Text: "Let me look."},
		provider.ToolCall{ID: "call_a", Name: "read", Arguments: []byte(`{"path":"a.go"}`)},
		provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 12, OutputTokens: 34},
	}
	if !streamprop.SameParts(parts, want) {
		t.Fatalf("got %#v\nwant %#v", streamprop.Normalize(parts), want)
	}
}
