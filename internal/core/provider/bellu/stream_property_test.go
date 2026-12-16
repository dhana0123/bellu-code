package bellu_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/bellu"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

var _ = time.Second

func serve(t testing.TB, body *atomic.Value) provider.Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body.Load().(string))
	}))
	t.Cleanup(srv.Close)
	p, ok := bellu.New(bellu.Config{Inference: srv.URL, IdleTimeout: 5 * time.Second})
	if !ok {
		t.Fatal("bellu provider disabled")
	}
	return p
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
