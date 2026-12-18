package copilot_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/copilot"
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
	store := credential.Open(t.TempDir())
	err := store.Set(copilot.ProviderID, credential.Credential{
		Type: credential.TypeOAuth, Access: "gho_tok", Refresh: "gho_tok",
		Metadata: map[string]string{copilot.MetaAPIEndpoint: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	return copilot.New(copilot.Config{Store: store, IdleTimeout: 5 * time.Second})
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
