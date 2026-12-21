package osv

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

type outcomeKind int

const (
	outOK outcomeKind = iota
	outNetErr
	outTimeout
	outStatus
)

type outcome struct {
	kind   outcomeKind
	status int // for outStatus
}

func (o outcome) retryable() bool {
	switch o.kind {
	case outNetErr, outTimeout:
		return true
	case outStatus:
		return o.status == 429 || o.status >= 500
	}
	return false
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// scriptedTransport plays one outcome per attempt.
type scriptedTransport struct {
	outcomes []outcome
	calls    int
}

func (s *scriptedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	i := s.calls
	s.calls++
	if i >= len(s.outcomes) {
		return nil, errors.New("script exhausted")
	}
	o := s.outcomes[i]
	switch o.kind {
	case outNetErr:
		return nil, errors.New("connection refused")
	case outTimeout:
		return nil, timeoutErr{}
	case outStatus:
		return &http.Response{StatusCode: o.status, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}, Request: r}, nil
	}
	body := `{"id":"GHSA-test","summary":"attempt-` + string(rune('a'+i)) + `"}`
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

var outcomeGen = rapid.Custom(func(t *rapid.T) outcome {
	switch rapid.IntRange(0, 3).Draw(t, "kind") {
	case 0:
		return outcome{kind: outOK}
	case 1:
		return outcome{kind: outNetErr}
	case 2:
		return outcome{kind: outTimeout}
	}
	status := rapid.SampledFrom([]int{400, 401, 403, 404, 409, 422, 429, 500, 502, 503, 504}).Draw(t, "status")
	return outcome{kind: outStatus, status: status}
})

// Feature: onboarding-and-vuln-sources, Property 7: Bounded retries
// **Validates: Requirements 10.5**
func TestProperty7BoundedRetries(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		outcomes := rapid.SliceOfN(outcomeGen, MaxAttempts, 6).Draw(t, "outcomes")

		// Expected behaviour computed independently from the script.
		wantAttempts, wantOK, wantFinal := 0, false, outcome{}
		for i, o := range outcomes {
			if i >= MaxAttempts {
				break
			}
			wantAttempts++
			if o.kind == outOK {
				wantOK = true
				break
			}
			wantFinal = o
			if !o.retryable() {
				break
			}
		}

		tr := &scriptedTransport{outcomes: outcomes}
		var sleeps []time.Duration
		c := New(Options{
			BaseURL: "http://osv.invalid",
			HTTP:    &http.Client{Transport: tr},
			Sleep: func(ctx context.Context, d time.Duration) error {
				sleeps = append(sleeps, d)
				return nil
			},
		})
		v, err := c.GetVuln(context.Background(), "GHSA-test")

		if tr.calls > MaxAttempts {
			t.Fatalf("made %d attempts, max %d", tr.calls, MaxAttempts)
		}
		if tr.calls != wantAttempts {
			t.Fatalf("attempts = %d, want %d (outcomes %+v)", tr.calls, wantAttempts, outcomes)
		}
		if len(sleeps) != wantAttempts-1 {
			t.Fatalf("sleeps = %d, want %d", len(sleeps), wantAttempts-1)
		}
		if wantOK {
			if err != nil {
				t.Fatalf("expected success, got %v", err)
			}
			wantSummary := "attempt-" + string(rune('a'+wantAttempts-1))
			if v.ID != "GHSA-test" || v.Summary != wantSummary {
				t.Fatalf("data %+v not from first successful attempt %q", v, wantSummary)
			}
			return
		}
		var oe *Error
		if !errors.As(err, &oe) {
			t.Fatalf("expected *Error, got %v", err)
		}
		if wantFinal.kind == outStatus {
			if oe.Cause != CauseOSVError || oe.Status != wantFinal.status {
				t.Fatalf("error %+v, want osv_error status %d", oe, wantFinal.status)
			}
		} else if wantFinal.kind == outTimeout && oe.Cause != CauseTimeout {
			t.Fatalf("cause %q, want timeout", oe.Cause)
		} else if wantFinal.kind == outNetErr && oe.Cause != CauseConnection {
			t.Fatalf("cause %q, want connection_failure", oe.Cause)
		}
		// Retries are exhausted only when every attempt was retryable and the budget was used.
		if !wantFinal.retryable() && wantAttempts > 0 && tr.calls < len(outcomes) && tr.calls != wantAttempts {
			t.Fatalf("retried a non-retryable outcome")
		}
	})
}
