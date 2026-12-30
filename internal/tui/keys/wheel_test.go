package keys

import (
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

func TestWheelStepWithoutAccelerationIsTheSpeed(t *testing.T) {
	t0 := time.Unix(100, 0)
	for _, gap := range []time.Duration{0, 10 * time.Millisecond, time.Second} {
		if rows, _ := WheelStep(t0, t0.Add(gap), 5, 4, false); rows != 4 {
			t.Fatalf("gap %v: %d rows, want 4", gap, rows)
		}
	}
}

func TestWheelStepBurstGrowsToThreeTimesTheSpeedAndResets(t *testing.T) {
	now := time.Unix(100, 0)
	var prev time.Time
	n := 0
	var got []int
	for i := 0; i < 12; i++ {
		var rows int
		rows, n = WheelStep(prev, now, n, 2, true)
		got = append(got, rows)
		prev, now = now, now.Add(50*time.Millisecond)
	}
	want := []int{1, 2, 3, 4, 5, 6, 6, 6, 6, 6, 6, 6}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rows %v, want %v", got, want)
		}
	}
	if rows, k := WheelStep(prev, prev.Add(WheelBurst), n, 2, true); rows != 1 || k != 1 {
		t.Fatalf("after 150 ms: %d rows, event %d", rows, k)
	}
}

// Feature: bellu-code-tui, Property 76: Wheel steps are bounded and reset
// **Validates: Requirements 21.94, 21.95**
func TestPropWheelStepBoundedAndReset(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		speed := rapid.IntRange(1, 20).Draw(t, "speed")
		accel := rapid.Bool().Draw(t, "accel")
		now := time.Unix(1000, 0)
		var prev time.Time
		n, prevRows := 0, 0
		events := rapid.IntRange(1, 80).Draw(t, "events")
		for i := 0; i < events; i++ {
			// Gaps cluster around the 150 ms boundary so both sides are hit.
			gap := time.Duration(rapid.OneOf(
				rapid.IntRange(0, 400),
				rapid.IntRange(145, 155),
				rapid.IntRange(0, 20),
			).Draw(t, "gapMs")) * time.Millisecond
			now = now.Add(gap)
			var rows int
			rows, n = WheelStep(prev, now, n, speed, accel)
			newBurst := prev.IsZero() || gap >= WheelBurst
			switch {
			case !accel && rows != speed:
				t.Fatalf("no acceleration: %d rows, speed %d", rows, speed)
			case accel && (rows < 1 || rows > 3*speed):
				t.Fatalf("%d rows outside 1..%d", rows, 3*speed)
			case accel && newBurst && rows != 1:
				t.Fatalf("event %d after gap %v: %d rows, want 1", i, gap, rows)
			case accel && !newBurst && rows < prevRows:
				t.Fatalf("event %d inside a burst fell from %d to %d rows", i, prevRows, rows)
			case newBurst && n != 1:
				t.Fatalf("event %d starts a burst but is number %d", i, n)
			}
			prev, prevRows = now, rows
		}
	})
}
