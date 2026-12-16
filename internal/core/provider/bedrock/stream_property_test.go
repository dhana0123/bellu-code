package bedrock

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
	})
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
