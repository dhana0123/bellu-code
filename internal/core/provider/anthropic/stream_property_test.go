package anthropic_test

import (
	"context"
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
	"github.com/dhana0123/bellu-code/internal/core/provider/anthropic"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

type m = map[string]any

func frame(event string, v any) string {
	return "event: " + event + "\n" + streamprop.Frame(v)
}

// wire encodes s as Messages SSE. beforeFinish stops before message_delta.
func wire(s streamprop.Script) (full, beforeFinish string) {
	var b strings.Builder
	b.WriteString(frame("message_start", m{"type": "message_start", "message": m{"usage": m{"input_tokens": s.In, "output_tokens": 1}}}))
	for i, it := range s.Items {
		start := func(cb m) {
			b.WriteString(frame("content_block_start", m{"type": "content_block_start", "index": i, "content_block": cb}))
		}
		delta := func(d m) {
			b.WriteString(frame("content_block_delta", m{"type": "content_block_delta", "index": i, "delta": d}))
		}
		switch it.Kind {
		case streamprop.Text:
			start(m{"type": "text", "text": ""})
			for _, c := range it.Chunks {
				delta(m{"type": "text_delta", "text": c})
			}
		case streamprop.Reasoning:
			start(m{"type": "thinking", "thinking": ""})
			for _, c := range it.Chunks {
				delta(m{"type": "thinking_delta", "thinking": c})
			}
		case streamprop.Tool:
			start(m{"type": "tool_use", "id": it.ID, "name": it.Name, "input": m{}})
			for _, f := range it.Frags {
				delta(m{"type": "input_json_delta", "partial_json": f})
			}
		}
		b.WriteString(frame("content_block_stop", m{"type": "content_block_stop", "index": i}))
	}
	beforeFinish = b.String()
	reason := "end_turn"
	if s.HasTool() {
		reason = "tool_use"
	}
	b.WriteString(frame("message_delta", m{"type": "message_delta", "delta": m{"stop_reason": reason}, "usage": m{"output_tokens": s.Out}}))
	b.WriteString(frame("message_stop", m{"type": "message_stop"}))
	return b.String(), beforeFinish
}

func serve(t testing.TB, body *atomic.Value) *anthropic.Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body.Load().(string))
	}))
	t.Cleanup(srv.Close)
	return anthropic.New(anthropic.Config{BaseURL: srv.URL, APIKey: func() string { return "k" }, IdleTimeout: 5 * time.Second})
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
	raw, err := os.ReadFile("testdata/messages.sse")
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
		provider.ToolCall{ID: "toolu_a", Name: "read", Arguments: []byte(`{"path":"a.go"}`)},
		provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 12, OutputTokens: 34},
	}
	if !streamprop.SameParts(parts, want) {
		t.Fatalf("got %#v\nwant %#v", streamprop.Normalize(parts), want)
	}
}
