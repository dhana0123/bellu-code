package bskgcache

import (
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 41: BSKG batching and rate limit
//
// **Validates: Requirements 15.10**

// batchingWindow is the rate-limit window. The limiter spaces requests by
// time.Minute/rpm rounded down to a nanosecond, so a window a hair shorter than
// 60s is used to keep integer rounding from counting one extra request.
const batchingWindow = time.Minute - time.Millisecond

// batchingCheckWindows fails when any window of batchingWindow starting at an
// accepted request holds more than rpm requests.
func batchingCheckWindows(t *rapid.T, sent []time.Time, rpm int) {
	for i := 0; i+rpm < len(sent); i++ {
		if span := sent[i+rpm].Sub(sent[i]); span < batchingWindow {
			t.Fatalf("rpm=%d: %d requests within %s (starting at request %d)", rpm, rpm+1, span, i)
		}
	}
}

func TestBatchingGroupsNeverExceedBatchSize(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		total := rapid.IntRange(0, 400).Draw(t, "queued")
		size := rapid.IntRange(1, 150).Draw(t, "batch_size")
		dupes := rapid.IntRange(0, 3).Draw(t, "duplicates")

		q := newQueue()
		want := map[string]bool{}
		for i := 0; i < total; i++ {
			purl := fmt.Sprintf("pkg:npm/p%04d", i)
			want[purl] = true
			for d := 0; d <= dupes; d++ {
				q.add(purl, fmt.Sprintf("e%d-%d", i, d))
			}
		}

		got := map[string]bool{}
		groups := 0
		for q.len() > 0 {
			group := q.take(size)
			if len(group) == 0 || len(group) > size {
				t.Fatalf("group size %d, batch_size %d", len(group), size)
			}
			for _, it := range group {
				if got[it.purl] {
					t.Fatalf("%s taken twice", it.purl)
				}
				got[it.purl] = true
			}
			groups++
		}
		if len(got) != len(want) {
			t.Fatalf("took %d packages, queued %d", len(got), len(want))
		}
		if wantGroups := (total + size - 1) / size; groups != wantGroups {
			t.Fatalf("groups = %d, want %d", groups, wantGroups)
		}
	})
}

func TestBatchingLimiterNeverExceedsRequestsPerMinute(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rpm := rapid.IntRange(1, 600).Draw(t, "requests_per_minute")
		attempts := rapid.IntRange(1, 1500).Draw(t, "attempts")
		interval := time.Minute / time.Duration(rpm)
		l := newLimiter(rpm)

		clock := time.Unix(1_700_000_000, 0)
		var sent []time.Time
		for i := 0; i < attempts; i++ {
			// Gaps from zero up to 1.5 intervals: bursts, steady load and idle gaps.
			gap := time.Duration(rapid.Int64Range(0, int64(interval)*3/2).Draw(t, "gap"))
			clock = clock.Add(gap)
			if l.AllowN(clock, 1) {
				sent = append(sent, clock)
			}
		}
		batchingCheckWindows(t, sent, rpm)
	})
}

func TestBatchingLimiterWaitingCallersStaySpaced(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rpm := rapid.IntRange(1, 600).Draw(t, "requests_per_minute")
		n := rapid.IntRange(2, 800).Draw(t, "callers")
		l := newLimiter(rpm)

		// Each caller waits for its reservation on a fake clock, as drain does
		// with the real one, then sends at once.
		clock := time.Unix(1_700_000_000, 0)
		var sent []time.Time
		for i := 0; i < n; i++ {
			r := l.ReserveN(clock, 1)
			if !r.OK() {
				t.Fatalf("reservation %d refused", i)
			}
			clock = clock.Add(r.DelayFrom(clock))
			sent = append(sent, clock)
		}
		batchingCheckWindows(t, sent, rpm)
	})
}
