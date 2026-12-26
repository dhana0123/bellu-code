package app

import (
	"sort"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 50: Redraw rate is capped at 60 per second
// Validates: Requirements 17.3
func TestPropRedrawRateCapped(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		// Dirty marks at millisecond offsets over a random span of up to 5 s,
		// including dense bursts (many marks on the same or adjacent milliseconds).
		span := rapid.IntRange(1, 5000).Draw(rt, "spanMs")
		n := rapid.IntRange(1, 400).Draw(rt, "marks")
		marks := make([]int, n)
		for i := range marks {
			marks[i] = rapid.IntRange(0, span).Draw(rt, "markMs")
		}
		// Sustained bursts: a mark every gap ms (1..16) for up to 3 s, the load that
		// keeps the coalescer drawing back to back.
		if rapid.Bool().Draw(rt, "sustained") {
			gap := rapid.IntRange(1, 16).Draw(rt, "gapMs")
			start := rapid.IntRange(0, 500).Draw(rt, "startMs")
			length := rapid.IntRange(1000, 3000).Draw(rt, "lengthMs")
			for ms := start; ms <= start+length; ms += gap {
				marks = append(marks, ms)
			}
		}
		sort.Ints(marks)

		base := time.Unix(1000, 0)
		at := func(ms int) time.Time { return base.Add(time.Duration(ms) * time.Millisecond) }

		c := NewCoalescer(0)
		var renders []int
		firstDirty := -1 // time of the oldest unrendered mark
		maxLatency := 0
		tickAt := -1 // scheduled tick time in ms, -1 when none
		const never = int(^uint(0) >> 1)

		i := 0
		for i < len(marks) || tickAt >= 0 {
			nextMark := never
			if i < len(marks) {
				nextMark = marks[i]
			}
			nextTick := never
			if tickAt >= 0 {
				nextTick = tickAt
			}
			if nextMark <= nextTick {
				now := marks[i]
				i++
				if firstDirty < 0 {
					firstDirty = now
				}
				if arm, d := c.MarkDirty(at(now)); arm {
					// Round the delay up to whole milliseconds, as a timer would not fire early.
					ms := int((d + time.Millisecond - 1) / time.Millisecond)
					tickAt = now + ms
				}
				continue
			}
			now := tickAt
			tickAt = -1
			if c.Tick(at(now)) {
				renders = append(renders, now)
				if lat := now - firstDirty; lat > maxLatency {
					maxLatency = lat
				}
				firstDirty = -1
			}
		}

		if firstDirty >= 0 {
			rt.Fatalf("dirty mark at %d ms was never rendered", firstDirty)
		}
		if maxLatency > 100 {
			rt.Fatalf("a dirty mark waited %d ms for a frame, want <= 100 (marks=%v renders=%v)", maxLatency, marks, renders)
		}
		// In every closed 1 s window starting at a render, at most 60 frames.
		for a := range renders {
			count := 0
			for b := a; b < len(renders) && renders[b]-renders[a] <= 1000; b++ {
				count++
			}
			if count > 60 {
				rt.Fatalf("%d frames in the closed window [%d ms, %d ms], want <= 60 (renders=%v)",
					count, renders[a], renders[a]+1000, renders)
			}
		}
	})
}
