package store

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 30: Interrupt requires a busy session and a second press within 2 seconds
// **Validates: Requirements 9.16, 9.17**
func TestPropInterrupt(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		st := InterruptState{}
		var now int64 = rapid.Int64Range(0, 1_000_000).Draw(rt, "start")
		// Reference model: armed first-press time, if any.
		armed := false
		var at int64
		steps := rapid.IntRange(1, 60).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			// Mix of small gaps around the 2000 ms boundary and large gaps.
			gap := rapid.OneOf(
				rapid.Int64Range(0, 4000),
				rapid.SampledFrom([]int64{0, 1, 1999, 2000, 2001}),
				rapid.Int64Range(0, 100_000),
			).Draw(rt, "gap")
			now += gap
			busy := rapid.Bool().Draw(rt, "busy")

			var want InterruptAction
			switch {
			case !busy:
				want, armed = InterruptNone, false
			case armed && now-at <= 2000:
				want, armed = InterruptConfirm, false
			default:
				want, armed, at = InterruptRequest, true, now
			}
			var got InterruptAction
			st, got = InterruptPress(st, busy, now)
			if got != want {
				rt.Fatalf("step %d busy=%v now=%d: action=%v want %v", i, busy, now, got, want)
			}
			if st.Armed != armed || (armed && st.At != at) {
				rt.Fatalf("step %d: state=%+v, want armed=%v at=%d", i, st, armed, at)
			}
		}
	})
}
