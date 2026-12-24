package agent

import (
	"math"
	"testing"

	"pgregory.net/rapid"
)

// Feature: adaptive-model-layer, Property 16: Output limit is bounded and fitted
// **Validates: Requirements 6.2, 6.3, 6.4, 6.5**
func TestProperty16OutputLimitBoundedAndFitted(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		contextLimit := rapid.IntRange(0, 2_000_000).Draw(t, "contextLimit")
		outputLimit := rapid.IntRange(0, 500_000).Draw(t, "outputLimit")
		measured := rapid.IntRange(0, 2_000_000).Draw(t, "measured")
		estimated := rapid.IntRange(0, 2_000_000).Draw(t, "estimated")
		headroom := rapid.Float64Range(0, 0.05).Draw(t, "headroom")

		got := OutputLimitFor(contextLimit, outputLimit, measured, estimated, headroom)

		requested := outputLimit
		if requested == 0 {
			requested = 32_000
		}
		requested = min(requested, 256_000)

		if got < min(1024, requested) {
			t.Fatalf("result %d below min(1024, requested %d)", got, requested)
		}
		if got > 256_000 {
			t.Fatalf("result %d above 256000", got)
		}
		if got > requested {
			t.Fatalf("result %d above requested %d", got, requested)
		}
		room := int(math.Floor(float64(contextLimit)*(1-headroom))) -
			measured - int(math.Ceil(float64(estimated)*1.15))
		if (contextLimit == 0 || room >= requested) && got != requested {
			t.Fatalf("result %d, want requested %d (room %d)", got, requested, room)
		}
		if contextLimit > 0 && room < requested {
			if want := min(requested, max(1024, room)); got != want {
				t.Fatalf("result %d, want %d (room %d, requested %d)", got, want, room, requested)
			}
		}
	})
}
