package agent_test

import (
	"context"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
)

// Feature: bellu-code-clean-rebuild, Property 18: Retry schedule
//
// **Validates: Requirements 7.4**
func TestProperty18RetrySchedule(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		maxRetries := rapid.IntRange(0, 10).Draw(rt, "max_retries")
		failures := rapid.IntRange(0, maxRetries+4).Draw(rt, "failures")

		turns := make([]fake.Turn, 0, failures+1)
		for i := 0; i < failures; i++ {
			turns = append(turns, rateLimited())
		}
		turns = append(turns, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})

		p := fake.New(turns...)
		clk := &fakeClock{}
		r, _, _, _ := retryRunner(t, p, &maxRetries, clk)
		if _, err := r.Start(context.Background(), prompt()); err != nil {
			rt.Fatal(err)
		}
		_ = r.Wait(context.Background())

		retries := min(failures, maxRetries)
		if got := len(p.Requests()); got != retries+1 || got > 1+maxRetries {
			rt.Fatalf("requests = %d, want %d (max_retries %d, failures %d)", got, retries+1, maxRetries, failures)
		}
		if len(clk.slept) != retries {
			rt.Fatalf("delays = %v, want %d of them", clk.slept, retries)
		}
		for k, d := range clk.slept {
			// The runner's jitter source is fixed at the middle (factor 1).
			want := min(2*time.Second<<min(k, 4), 10*time.Second)
			if d != want {
				rt.Fatalf("delay before retry %d = %v, want %v", k+1, d, want)
			}
		}
	})
}

// Feature: bellu-agent-parity, Property 25: Retry schedule
//
// **Validates: Requirements 15.1, 15.5**
func TestParityProperty25RetrySchedule(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		maxRetries := rapid.IntRange(0, 12).Draw(rt, "max_retries")
		u := rapid.Float64Range(0, 0.999).Draw(rt, "jitter")
		pol := agent.NewRetryPolicy(maxRetries, &fakeClock{}, func() float64 { return u })
		kinds := rapid.SliceOfN(rapid.SampledFrom([]provider.ErrKind{provider.KindRateLimit, provider.KindTimeout, provider.KindServer}), 1, 20).Draw(rt, "failures")
		granted, timeouts := 0, 0
		for _, kind := range kinds {
			e := retryErr(kind)
			if kind == provider.KindRateLimit {
				e.RetryAfter = time.Duration(rapid.IntRange(0, 20*60).Draw(rt, "retry_after")) * time.Second
			}
			d, ok := pol.Next(e)
			limit := min(maxRetries, 10)
			wantOK := granted < limit && (kind != provider.KindTimeout || timeouts < 3)
			if ok != wantOK {
				rt.Fatalf("retry %d (%s): ok %v, want %v", granted, kind, ok, wantOK)
			}
			if !ok {
				continue
			}
			base := min(2*time.Second<<min(granted, 4), 10*time.Second)
			lo, hi := time.Duration(float64(base)*0.8), time.Duration(float64(base)*1.2)
			ra := min(e.RetryAfter, 15*time.Minute)
			if ra > hi {
				lo, hi = ra, ra
			}
			if d < lo || d > hi {
				rt.Fatalf("delay %v outside [%v, %v] (base %v, retry-after %v)", d, lo, hi, base, e.RetryAfter)
			}
			granted++
			if kind == provider.KindTimeout {
				timeouts++
			}
		}
		if granted > 10 || timeouts > 3 {
			rt.Fatalf("granted %d timeouts %d", granted, timeouts)
		}
	})
}

// Feature: bellu-agent-parity, Property 25: Retry schedule
//
// A retryable failure after output started adds exactly one synthetic
// continue message; one before any output adds none.
//
// **Validates: Requirements 15.1, 15.5**
func TestParityProperty25ContinueMessage(t *testing.T) {
	tt := t
	rapid.Check(t, func(rt *rapid.T) {
		failures := rapid.SliceOfN(rapid.Bool(), 0, 4).Draw(rt, "outputBeforeFailure")
		var turns []fake.Turn
		want := 0
		for _, output := range failures {
			turn := rateLimited()
			if output {
				turn.Parts = []provider.Part{provider.TextDelta{Text: "partial"}}
				want++
			}
			turns = append(turns, turn)
		}
		turns = append(turns, fake.Turn{Parts: []provider.Part{provider.TextDelta{Text: "ok"}}})
		p := fake.New(turns...)
		r, st, _, sid := retryRunner(tt, p, nil, &fakeClock{})
		if _, err := r.Start(context.Background(), prompt()); err != nil {
			rt.Fatal(err)
		}
		_ = r.Wait(context.Background())
		msgs, _ := st.Messages(context.Background(), sid)
		got := 0
		for _, m := range msgs {
			if m.Message.Synthetic {
				got++
			}
		}
		if got != want {
			rt.Fatalf("continue messages = %d, want %d", got, want)
		}
	})
}
