package openaicompat_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

func serve(t testing.TB, body *atomic.Value) *openaicompat.Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body.Load().(string))
	}))
	t.Cleanup(srv.Close)
	return openaicompat.New(openaicompat.Config{BaseURL: srv.URL, IdleTimeout: 5 * time.Second})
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
		s := streamprop.Gen(true).Draw(t, "script")
		full, _ := streamprop.ChatWire(s)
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
		s := streamprop.Gen(true).Draw(t, "script")
		_, cut := streamprop.ChatWire(s)
		body.Store(cut)
		parts, err := run(p)
		streamprop.CheckTruncated(t, parts, err)
	})
}

func TestStreamFixtureOrder(t *testing.T) {
	raw, err := os.ReadFile("testdata/chat.sse")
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
		provider.ReasoningEnd{Signature: "openaicompat:text"},
		provider.TextDelta{Text: "Let me look."},
		provider.ToolCall{ID: "call_a", Name: "read", Arguments: []byte(`{"path":"a.go"}`)},
		provider.ToolCall{ID: "call_b", Name: "ls", Arguments: []byte(`{}`)},
		provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 12, OutputTokens: 34},
	}
	if !streamprop.SameParts(parts, want) {
		t.Fatalf("got %#v\nwant %#v", streamprop.Normalize(parts), want)
	}
}
