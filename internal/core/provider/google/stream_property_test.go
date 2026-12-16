package google_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/google"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

type m = map[string]any

// wire encodes s as streamGenerateContent SSE. Each script item is one chunk.
// Usage and finishReason arrive only in the last chunk, so beforeFinish is the
// stream without it.
func wire(s streamprop.Script) (full, beforeFinish string) {
	var b strings.Builder
	chunk := func(parts []any, extra m) {
		c := m{"content": m{"role": "model", "parts": parts}}
		for k, v := range extra {
			c[k] = v
		}
		b.WriteString(streamprop.Frame(m{"candidates": []any{c}}))
	}
	for _, it := range s.Items {
		switch it.Kind {
		case streamprop.Text:
			for _, c := range it.Chunks {
				chunk([]any{m{"text": c}}, nil)
			}
		case streamprop.Reasoning:
			for _, c := range it.Chunks {
				chunk([]any{m{"text": c, "thought": true}}, nil)
			}
		case streamprop.Tool:
			chunk([]any{m{"functionCall": m{"id": it.ID, "name": it.Name, "args": json.RawMessage(it.Args)}}}, nil)
		}
	}
	beforeFinish = b.String()
	last := m{"candidates": []any{m{"content": m{"role": "model", "parts": []any{}}, "finishReason": "STOP"}},
		"usageMetadata": m{"promptTokenCount": s.In, "candidatesTokenCount": s.Out}}
	b.WriteString(streamprop.Frame(last))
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
	return google.New(google.Config{BaseURL: srv.URL, APIKey: func() string { return "k" }, IdleTimeout: 5 * time.Second})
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
	raw, err := os.ReadFile("testdata/stream.sse")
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
