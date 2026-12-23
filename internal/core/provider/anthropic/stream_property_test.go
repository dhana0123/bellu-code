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
		provider.ReasoningEnd{},
		provider.TextDelta{Text: "Let me look."},
		provider.ToolCall{ID: "toolu_a", Name: "read", Arguments: []byte(`{"path":"a.go"}`)},
		provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 12, OutputTokens: 34},
	}
	if !streamprop.SameParts(parts, want) {
		t.Fatalf("got %#v\nwant %#v", streamprop.Normalize(parts), want)
	}
}

// thinkingWire encodes a GenThinking script as Messages SSE frames, one string
// per event. Each thinking block's signature is split into signature_delta
// chunks; blocks whose index is in noStop get no content_block_stop.
func thinkingWire(s streamprop.Script, sigChunks [][]string, noStop map[int]bool) []string {
	var out []string
	add := func(event string, v any) { out = append(out, frame(event, v)) }
	add("message_start", m{"type": "message_start", "message": m{"usage": m{"input_tokens": s.In, "output_tokens": 1}}})
	for i, it := range s.Items {
		start := func(cb m) {
			add("content_block_start", m{"type": "content_block_start", "index": i, "content_block": cb})
		}
		delta := func(d m) {
			add("content_block_delta", m{"type": "content_block_delta", "index": i, "delta": d})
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
			for _, c := range sigChunks[i] {
				delta(m{"type": "signature_delta", "signature": c})
			}
		case streamprop.Redacted:
			start(m{"type": "redacted_thinking", "data": it.Data})
		case streamprop.Tool:
			start(m{"type": "tool_use", "id": it.ID, "name": it.Name, "input": m{}})
			for _, f := range it.Frags {
				delta(m{"type": "input_json_delta", "partial_json": f})
			}
		}
		if !noStop[i] {
			add("content_block_stop", m{"type": "content_block_stop", "index": i})
		}
	}
	reason := "end_turn"
	if s.HasTool() {
		reason = "tool_use"
	}
	add("message_delta", m{"type": "message_delta", "delta": m{"stop_reason": reason}, "usage": m{"output_tokens": s.Out}})
	add("message_stop", m{"type": "message_stop"})
	return out
}

// thinkingExpected is s.Expected() without the ReasoningEnd of each thinking
// block in noStop (Req 5.9).
func thinkingExpected(s streamprop.Script, noStop map[int]bool) []provider.Part {
	var raw []provider.Part
	for i, it := range s.Items {
		switch it.Kind {
		case streamprop.Text:
			for _, c := range it.Chunks {
				raw = append(raw, provider.TextDelta{Text: c})
			}
		case streamprop.Reasoning:
			for _, c := range it.Chunks {
				raw = append(raw, provider.ReasoningDelta{Text: c})
			}
			if !noStop[i] {
				raw = append(raw, provider.ReasoningEnd{Signature: it.Signature})
			}
		case streamprop.Redacted:
			raw = append(raw, provider.RedactedReasoning{Data: it.Data})
		case streamprop.Tool:
			raw = append(raw, provider.ToolCall{ID: it.ID, Name: it.Name, Arguments: it.Args})
		}
	}
	return append(streamprop.Normalize(raw), provider.Finish{Reason: s.WantReason(), InputTokens: s.In, OutputTokens: s.Out})
}

// drawSigChunks splits sig into 0..4 non-empty chunks (none when sig is "").
func drawSigChunks(t *rapid.T, sig string) []string {
	if sig == "" {
		return nil
	}
	cuts := rapid.SliceOfN(rapid.IntRange(0, len(sig)), 0, 3).Draw(t, "sigCuts")
	var out []string
	prev := 0
	for _, c := range append(sortInts(cuts), len(sig)) {
		if c > prev {
			out = append(out, sig[prev:c])
			prev = c
		}
	}
	return out
}

func sortInts(xs []int) []int {
	xs = append([]int(nil), xs...)
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
	return xs
}

// malformedReasoning draws one reasoning event the adapter must skip (Req
// 4.6): a delta with its field missing, an undecodable delta, a signature for
// no open thinking block, or a redacted block with no data.
func malformedReasoning(t *rapid.T, n int) []string {
	idx := rapid.IntRange(0, n).Draw(t, "badIndex")
	delta := func(d m) string {
		return frame("content_block_delta", m{"type": "content_block_delta", "index": idx, "delta": d})
	}
	switch rapid.IntRange(0, 4).Draw(t, "badKind") {
	case 0:
		return []string{delta(m{"type": "thinking_delta"})}
	case 1:
		return []string{delta(m{"type": "thinking_delta", "thinking": 1})}
	case 2:
		return []string{delta(m{"type": "signature_delta"})}
	case 3:
		return []string{frame("content_block_delta", m{"type": "content_block_delta", "index": 900, "delta": m{"type": "signature_delta", "signature": "orphan"}})}
	default:
		return []string{
			frame("content_block_start", m{"type": "content_block_start", "index": 901, "content_block": m{"type": "redacted_thinking"}}),
			frame("content_block_stop", m{"type": "content_block_stop", "index": 901}),
		}
	}
}

// Feature: reasoning-timeline-parity, Property 7: Anthropic and Bedrock streams capture signatures and redacted blocks
// **Validates: Requirements 4.6, 5.1, 5.2, 5.4**
func TestPropStreamCapturesThinking(t *testing.T) {
	var body atomic.Value
	p := serve(t, &body)
	rapid.Check(t, func(t *rapid.T) {
		s := streamprop.GenThinking(false).Draw(t, "script")
		sigChunks := make([][]string, len(s.Items))
		noStop := map[int]bool{}
		for i, it := range s.Items {
			if it.Kind == streamprop.Reasoning {
				sigChunks[i] = drawSigChunks(t, it.Signature)
				noStop[i] = rapid.IntRange(0, 4).Draw(t, "noStop") == 0
			}
		}
		clean := thinkingWire(s, sigChunks, noStop)
		// Insert malformed reasoning events after message_start and before
		// message_delta.
		dirty := []string{clean[0]}
		for _, e := range clean[1 : len(clean)-2] {
			for k := rapid.IntRange(0, 2).Draw(t, "bad"); k > 0; k-- {
				dirty = append(dirty, malformedReasoning(t, len(s.Items))...)
			}
			dirty = append(dirty, e)
		}
		dirty = append(dirty, clean[len(clean)-2:]...)

		body.Store(strings.Join(clean, ""))
		cleanParts, err := run(p)
		if err != nil {
			t.Fatalf("clean stream error: %v", err)
		}
		want := thinkingExpected(s, noStop)
		if !streamprop.SameParts(cleanParts, want) {
			t.Fatalf("clean parts\ngot:  %#v\nwant: %#v", streamprop.Normalize(cleanParts), want)
		}

		body.Store(strings.Join(dirty, ""))
		dirtyParts, err := run(p)
		if err != nil {
			t.Fatalf("stream with malformed events error: %v", err)
		}
		if !streamprop.SameParts(dirtyParts, streamprop.Normalize(cleanParts)) {
			t.Fatalf("malformed events changed the parts\ngot:  %#v\nwant: %#v", streamprop.Normalize(dirtyParts), streamprop.Normalize(cleanParts))
		}
	})
}
