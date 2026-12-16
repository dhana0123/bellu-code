package event

import (
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 12: A slow client cannot hurt others.
//
// **Validates: Requirements 11.7**
func TestPropertySlowSubscriberDoesNotHurtOthers(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		b := New()
		readers := make([]*Subscription, rapid.IntRange(1, 4).Draw(t, "readers"))
		for i := range readers {
			readers[i] = b.Subscribe()
		}
		stalled := make([]*Subscription, rapid.IntRange(1, 4).Draw(t, "stalled"))
		for i := range stalled {
			stalled[i] = b.Subscribe()
		}
		n := rapid.IntRange(1, SubscriberBuffer+500).Draw(t, "events")

		got := make([][]uint64, len(readers))
		var published []uint64
		for i := 0; i < n; i++ {
			// Publish never blocks even though stalled queues fill up.
			ev := b.Publish("test", nil)
			published = append(published, ev.ID)
			// Reading subscribers keep up: take the event just delivered.
			for r, s := range readers {
				e, ok := <-s.C
				if !ok {
					t.Fatalf("reading subscriber %d closed after %d events", r, i+1)
				}
				got[r] = append(got[r], e.ID)
			}
		}

		for r := range readers {
			if len(got[r]) != n {
				t.Fatalf("reader %d got %d events, want %d", r, len(got[r]), n)
			}
			for i, id := range got[r] {
				if id != published[i] {
					t.Fatalf("reader %d event %d: id %d, want %d", r, i, id, published[i])
				}
			}
		}

		for si, s := range stalled {
			queued := 0
			closed := false
			for !closed {
				select {
				case _, ok := <-s.C:
					if !ok {
						closed = true
					} else {
						queued++
					}
				default:
					goto drained
				}
			}
		drained:
			if n > SubscriberBuffer {
				if !closed {
					t.Fatalf("stalled %d not closed after %d events", si, n)
				}
				if queued != SubscriberBuffer {
					t.Fatalf("stalled %d queued %d, want %d", si, queued, SubscriberBuffer)
				}
			} else if closed || queued != n {
				t.Fatalf("stalled %d closed=%v queued=%d, want open with %d", si, closed, queued, n)
			}
		}
	})
}
