package streamprop

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// GenAnyEffort draws any effort, including none and off.
func GenAnyEffort(t *rapid.T, label string) provider.Effort {
	return rapid.SampledFrom([]provider.Effort{
		provider.EffortNone, provider.EffortOff, provider.EffortNoReasoning, provider.EffortMinimal,
		provider.EffortLow, provider.EffortMedium, provider.EffortHigh, provider.EffortXHigh, provider.EffortMax,
	}).Draw(t, label)
}

// RejectServer starts a server that answers every request with a 400
// invalid_request error body.
func RejectServer(tb testing.TB) *httptest.Server {
	tb.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","code":"invalid_request","message":"invalid_request"}}`)
	}))
	tb.Cleanup(srv.Close)
	return srv
}

// CheckReasoningSent drains a stream that must fail with a typed error and
// checks Error.ReasoningSent equals wrote (Property 15 of adaptive-model-layer).
func CheckReasoningSent(t *rapid.T, seq func(yield func(provider.Part, error) bool), wrote bool) {
	t.Helper()
	n := 0
	seq(func(_ provider.Part, err error) bool {
		if err == nil {
			return true
		}
		n++
		var pe *provider.Error
		if !errors.As(err, &pe) {
			t.Fatalf("error is not a *provider.Error: %v", err)
		}
		if pe.ReasoningSent != wrote {
			t.Fatalf("ReasoningSent = %v, reasoning key written = %v (%v)", pe.ReasoningSent, wrote, err)
		}
		return true
	})
	if n == 0 {
		t.Fatal("the rejecting server produced no error")
	}
}
