package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func wantKind(status int) (ErrKind, bool) {
	switch {
	case status == 429:
		return KindRateLimit, true
	case status == 408:
		return KindTimeout, true
	case status >= 500:
		return KindServer, true
	case status == 401 || status == 403:
		return KindAuth, false
	case status == 404:
		return KindUnknownModel, false
	case status == 402:
		return KindQuota, false
	default:
		return KindInvalidRequest, false
	}
}

// Feature: bellu-code-clean-rebuild, Property 17: Errors are classified
//
// **Validates: Requirements 7.3**
func TestPropertyHTTPStatusIsClassified(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		prov := rapid.StringMatching(`[a-z][a-z0-9-]{0,15}`).Draw(t, "provider")
		model := rapid.StringMatching(`[a-z][a-z0-9.:-]{0,23}`).Draw(t, "model")
		status := rapid.OneOf(
			rapid.SampledFrom([]int{400, 401, 403, 404, 408, 413, 422, 429, 500, 502, 503, 504, 529}),
			rapid.IntRange(400, 599),
		).Draw(t, "status")
		msg := rapid.String().Draw(t, "message")

		e := FromStatus(prov, model, status, msg)
		kind, retry := wantKind(status)
		if kind == KindInvalidRequest && TooLong(status, msg) {
			kind = KindContextOverflow
		}
		if e.Provider != prov || e.Model != model || e.Status != status {
			t.Fatalf("identity lost: %+v", e)
		}
		if e.Kind != kind || e.Retryable != retry {
			t.Fatalf("status %d: got kind=%s retryable=%v, want kind=%s retryable=%v", status, e.Kind, e.Retryable, kind, retry)
		}
		if msg != "" && e.Message != msg {
			t.Fatalf("message changed: %q", e.Message)
		}
		if IsRetryable(fmt.Errorf("wrap: %w", e)) != retry {
			t.Fatalf("IsRetryable disagrees for wrapped %+v", e)
		}
	})
}

// Feature: bellu-code-clean-rebuild, Property 17: Errors are classified
//
// **Validates: Requirements 7.3**
func TestPropertyTransportFailureIsClassified(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		prov := rapid.StringMatching(`[a-z][a-z0-9-]{0,15}`).Draw(t, "provider")
		model := rapid.StringMatching(`[a-z][a-z0-9.:-]{0,23}`).Draw(t, "model")
		text := rapid.StringMatching(`[a-z ]{1,20}`).Draw(t, "text")

		cases := map[string]struct {
			err   error
			kind  ErrKind
			retry bool
		}{
			"reset":    {errors.New(text), KindDropped, true},
			"eof":      {fmt.Errorf("%s: %w", text, io.ErrUnexpectedEOF), KindDropped, true},
			"deadline": {fmt.Errorf("%s: %w", text, context.DeadlineExceeded), KindTimeout, true},
		}
		name := rapid.SampledFrom([]string{"reset", "eof", "deadline"}).Draw(t, "failure")
		c := cases[name]

		var pe *Error
		if !errors.As(FromTransport(prov, model, c.err), &pe) {
			t.Fatalf("%s: not a typed error", name)
		}
		if pe.Provider != prov || pe.Model != model || pe.Status != 0 || pe.Kind != c.kind || pe.Retryable != c.retry {
			t.Fatalf("%s: got %+v", name, pe)
		}

		// A typed error passes through unchanged, even when wrapped.
		in := FromStatus(prov, model, http.StatusUnauthorized, text)
		if got := FromTransport("other", "other", fmt.Errorf("wrap: %w", in)); !errors.Is(got, error(in)) {
			t.Fatalf("typed error not preserved: %v", got)
		}

		// Caller cancellation is not a provider failure and is never retried.
		got := FromTransport(prov, model, fmt.Errorf("%s: %w", text, context.Canceled))
		if IsRetryable(got) || !errors.Is(got, context.Canceled) {
			t.Fatalf("cancellation misclassified: %v", got)
		}
		if FromTransport(prov, model, nil) != nil {
			t.Fatal("nil must stay nil")
		}
		if d := Dropped(prov, model); d.Kind != KindDropped || !d.Retryable || d.Provider != prov || d.Model != model {
			t.Fatalf("Dropped: %+v", d)
		}
	})
}

// Feature: bellu-code-clean-rebuild, Property 17: Errors are classified
//
// **Validates: Requirements 7.3**
func TestPropertyIdleStreamIsRetryableTimeout(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		prov := rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "provider")
		model := rapid.StringMatching(`[a-z0-9]{1,8}`).Draw(t, "model")

		pr, pw := io.Pipe() // never written to: the stream stays idle
		defer pw.Close()
		r := NewIdleReader(pr, time.Duration(rapid.IntRange(1, 10).Draw(t, "ms"))*time.Millisecond, prov, model)
		defer r.Close()

		_, err := r.Read(make([]byte, 8))
		var pe *Error
		if !errors.As(err, &pe) {
			t.Fatalf("want typed error, got %v", err)
		}
		if pe.Kind != KindTimeout || !pe.Retryable || pe.Provider != prov || pe.Model != model {
			t.Fatalf("got %+v", pe)
		}
	})
}
