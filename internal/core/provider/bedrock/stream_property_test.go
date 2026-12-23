package bedrock

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

type wireEvent struct {
	kind    string
	payload any
}

// converseWire encodes s as ConverseStream events. The returned count is the
// number of leading events that come before messageStop.
func converseWire(s streamprop.Script) (events []wireEvent, beforeFinish int) {
	add := func(kind string, payload any) { events = append(events, wireEvent{kind, payload}) }
	type obj = map[string]any
	add("messageStart", obj{"role": "assistant"})
	for i, it := range s.Items {
		delta := func(d obj) {
			add("contentBlockDelta", obj{"contentBlockIndex": i, "delta": d})
		}
		switch it.Kind {
		case streamprop.Text:
			for _, c := range it.Chunks {
				delta(obj{"text": c})
			}
		case streamprop.Reasoning:
			for _, c := range it.Chunks {
				delta(obj{"reasoningContent": obj{"text": c}})
			}
		case streamprop.Tool:
			add("contentBlockStart", obj{"contentBlockIndex": i, "start": obj{"toolUse": obj{"toolUseId": it.ID, "name": it.Name}}})
			for _, f := range it.Frags {
				delta(obj{"toolUse": obj{"input": f}})
			}
		}
		add("contentBlockStop", obj{"contentBlockIndex": i})
	}
	beforeFinish = len(events)
	reason := "end_turn"
	if s.HasTool() {
		reason = "tool_use"
	}
	add("messageStop", obj{"stopReason": reason})
	add("metadata", obj{"usage": obj{"inputTokens": s.In, "outputTokens": s.Out, "totalTokens": s.In + s.Out}})
	return events, beforeFinish
}

func serveEvents(t testing.TB, current *atomic.Pointer[[]wireEvent]) *Provider {
	t.Helper()
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		enc := eventstream.NewEncoder()
		for _, e := range *current.Load() {
			payload, err := json.Marshal(e.payload)
			if err != nil {
				t.Error(err)
				return
			}
			err = enc.Encode(w, eventstream.Message{
				Headers: eventstream.Headers{
					{Name: ":event-type", Value: eventstream.StringValue(e.kind)},
					{Name: ":message-type", Value: eventstream.StringValue("event")},
					{Name: ":content-type", Value: eventstream.StringValue("application/json")},
				},
				Payload: payload,
			})
			if err != nil {
				t.Error(err)
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return New(Config{
		Region:       "us-west-2",
		BaseEndpoint: srv.URL,
		Credentials:  credentials.NewStaticCredentialsProvider("AKID", "SECRET", ""),
		IdleTimeout:  5 * time.Second,
		HTTPClient:   &http.Client{Transport: bufferedBody{http.DefaultTransport}},
	})
}

// bufferedBody sends each request body from an in-memory copy. smithy-go
// closes the request body as soon as the response arrives, and its closed
// body's WriteTo returns io.EOF. On loopback the response can arrive while
// net/http is still probing the body for extra bytes; the probe then fails
// with that EOF, the transport closes the connection, and the response
// stream fails with "use of closed network connection".
type bufferedBody struct{ next http.RoundTripper }

func (b bufferedBody) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil && r.Body != http.NoBody {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		r = r.Clone(r.Context())
		r.Body = io.NopCloser(bytes.NewReader(data))
	}
	return b.next.RoundTrip(r)
}

func runStream(p *Provider) ([]provider.Part, error) {
	return streamprop.Collect(func(yield func(provider.Part, error) bool) {
		p.Stream(context.Background(), provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0"})(yield)
	})
}

// Feature: bellu-code-clean-rebuild, Property 16: Provider streams keep order
// **Validates: Requirements 7.2**
func TestPropStreamOrder(t *testing.T) {
	var cur atomic.Pointer[[]wireEvent]
	p := serveEvents(t, &cur)
	rapid.Check(t, func(t *rapid.T) {
		s := streamprop.Gen(false).Draw(t, "script")
		evs, _ := converseWire(s)
		cur.Store(&evs)
		parts, err := runStream(p)
		streamprop.Check(t, s, parts, err)
	})
}

// Feature: bellu-code-clean-rebuild, Property 16: Provider streams keep order
// **Validates: Requirements 7.2**
func TestPropTruncatedStreamHasNoFinish(t *testing.T) {
	var cur atomic.Pointer[[]wireEvent]
	p := serveEvents(t, &cur)
	rapid.Check(t, func(t *rapid.T) {
		s := streamprop.Gen(false).Draw(t, "script")
		evs, n := converseWire(s)
		cut := evs[:n]
		cur.Store(&cut)
		parts, err := runStream(p)
		streamprop.CheckTruncated(t, parts, err)
	})
}

// converseThinkingWire encodes a GenThinking script as ConverseStream events.
// Reasoning items stream text then signature deltas; Redacted items carry
// their Data bytes as redactedContent (base64 on the wire). Blocks whose index
// is in noStop get no contentBlockStop.
func converseThinkingWire(s streamprop.Script, sigChunks [][]string, noStop map[int]bool) []wireEvent {
	type obj = map[string]any
	var events []wireEvent
	add := func(kind string, payload any) { events = append(events, wireEvent{kind, payload}) }
	add("messageStart", obj{"role": "assistant"})
	for i, it := range s.Items {
		delta := func(d obj) {
			add("contentBlockDelta", obj{"contentBlockIndex": i, "delta": d})
		}
		switch it.Kind {
		case streamprop.Text:
			for _, c := range it.Chunks {
				delta(obj{"text": c})
			}
		case streamprop.Reasoning:
			for _, c := range it.Chunks {
				delta(obj{"reasoningContent": obj{"text": c}})
			}
			for _, c := range sigChunks[i] {
				delta(obj{"reasoningContent": obj{"signature": c}})
			}
		case streamprop.Redacted:
			delta(obj{"reasoningContent": obj{"redactedContent": base64.StdEncoding.EncodeToString([]byte(it.Data))}})
		case streamprop.Tool:
			add("contentBlockStart", obj{"contentBlockIndex": i, "start": obj{"toolUse": obj{"toolUseId": it.ID, "name": it.Name}}})
			for _, f := range it.Frags {
				delta(obj{"toolUse": obj{"input": f}})
			}
		}
		if !noStop[i] {
			add("contentBlockStop", obj{"contentBlockIndex": i})
		}
	}
	reason := "end_turn"
	if s.HasTool() {
		reason = "tool_use"
	}
	add("messageStop", obj{"stopReason": reason})
	add("metadata", obj{"usage": obj{"inputTokens": s.In, "outputTokens": s.Out, "totalTokens": s.In + s.Out}})
	return events
}

// converseThinkingExpected is s.Expected() with redacted data as the adapter
// re-encodes it and no ReasoningEnd for blocks in noStop.
func converseThinkingExpected(s streamprop.Script, noStop map[int]bool) []provider.Part {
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
			raw = append(raw, provider.RedactedReasoning{Data: base64.StdEncoding.EncodeToString([]byte(it.Data))})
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
	sort.Ints(cuts)
	var out []string
	prev := 0
	for _, c := range append(cuts, len(sig)) {
		if c > prev {
			out = append(out, sig[prev:c])
			prev = c
		}
	}
	return out
}

// malformedReasoning draws one reasoning delta the adapter must skip (Req
// 4.6): an empty signature, empty redacted content, or a signature with no
// block index.
func malformedReasoning(t *rapid.T, n int) wireEvent {
	type obj = map[string]any
	idx := rapid.IntRange(0, n).Draw(t, "badIndex")
	switch rapid.IntRange(0, 2).Draw(t, "badKind") {
	case 0:
		return wireEvent{"contentBlockDelta", obj{"contentBlockIndex": idx, "delta": obj{"reasoningContent": obj{"signature": ""}}}}
	case 1:
		return wireEvent{"contentBlockDelta", obj{"contentBlockIndex": idx, "delta": obj{"reasoningContent": obj{"redactedContent": ""}}}}
	default:
		return wireEvent{"contentBlockDelta", obj{"delta": obj{"reasoningContent": obj{"signature": "orphan"}}}}
	}
}

// Feature: reasoning-timeline-parity, Property 7: Anthropic and Bedrock streams capture signatures and redacted blocks
// **Validates: Requirements 4.6, 5.1, 5.2, 5.4**
func TestPropStreamCapturesThinking(t *testing.T) {
	var cur atomic.Pointer[[]wireEvent]
	p := serveEvents(t, &cur)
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
		clean := converseThinkingWire(s, sigChunks, noStop)
		// Insert malformed reasoning deltas after messageStart and before
		// messageStop.
		dirty := []wireEvent{clean[0]}
		for _, e := range clean[1 : len(clean)-2] {
			for k := rapid.IntRange(0, 2).Draw(t, "bad"); k > 0; k-- {
				dirty = append(dirty, malformedReasoning(t, len(s.Items)))
			}
			dirty = append(dirty, e)
		}
		dirty = append(dirty, clean[len(clean)-2:]...)

		cur.Store(&clean)
		cleanParts, err := runStream(p)
		if err != nil {
			t.Fatalf("clean stream error: %v", err)
		}
		want := converseThinkingExpected(s, noStop)
		if !streamprop.SameParts(cleanParts, want) {
			t.Fatalf("clean parts\ngot:  %#v\nwant: %#v", streamprop.Normalize(cleanParts), want)
		}

		cur.Store(&dirty)
		dirtyParts, err := runStream(p)
		if err != nil {
			t.Fatalf("stream with malformed events error: %v", err)
		}
		if !streamprop.SameParts(dirtyParts, streamprop.Normalize(cleanParts)) {
			t.Fatalf("malformed events changed the parts\ngot:  %#v\nwant: %#v", streamprop.Normalize(dirtyParts), streamprop.Normalize(cleanParts))
		}
	})
}
