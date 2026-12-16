package agent_test

import (
	"context"
	"testing"
	"time"

	"pgregory.net/rapid"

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
			want := time.Second << min(k, 5) // 1,2,4,8,16,32 -> capped below
			if want > 30*time.Second {
				want = 30 * time.Second
			}
			if d != want {
				rt.Fatalf("delay before retry %d = %v, want %v", k+1, d, want)
			}
		}
	})
}
