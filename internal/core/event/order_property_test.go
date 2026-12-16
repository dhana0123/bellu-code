package event

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 10: Event ids are ordered.
//
// **Validates: Requirements 11.1, 11.3**
func TestPropertyEventIDsAreOrdered(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		nSubs := rapid.IntRange(1, 4).Draw(t, "subscribers")
		nSessions := rapid.IntRange(1, 6).Draw(t, "sessions")
		nGoroutines := rapid.IntRange(1, 8).Draw(t, "goroutines")
		// Total stays below SubscriberBuffer so no subscriber is closed on full.
		perG := make([][]int, nGoroutines)
		total := 0
		for g := range perG {
			n := rapid.IntRange(0, 100).Draw(t, fmt.Sprintf("count%d", g))
			perG[g] = make([]int, n)
			for i := range perG[g] {
				perG[g][i] = rapid.IntRange(0, nSessions-1).Draw(t, fmt.Sprintf("session%d_%d", g, i))
			}
			total += n
		}

		b := New()
		subs := make([]*Subscription, nSubs)
		for i := range subs {
			subs[i] = b.Subscribe()
		}

		published := make([][]Event, nGoroutines)
		var wg sync.WaitGroup
		for g := range perG {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for _, s := range perG[g] {
					data := json.RawMessage(fmt.Sprintf(`{"sessionID":"s%d"}`, s))
					published[g] = append(published[g], b.Publish(TypeSessionUpdated, data))
				}
			}()
		}
		wg.Wait()

		// Ids are unique, and increasing within each publishing goroutine.
		seen := map[uint64]struct{}{}
		session := map[uint64]string{}
		for g, evs := range published {
			var prev uint64
			for i, e := range evs {
				if e.ID <= prev {
					t.Fatalf("goroutine %d: id %d not after %d", g, e.ID, prev)
				}
				prev = e.ID
				if _, dup := seen[e.ID]; dup {
					t.Fatalf("duplicate id %d", e.ID)
				}
				seen[e.ID] = struct{}{}
				session[e.ID] = fmt.Sprintf("s%d", perG[g][i])
			}
		}

		// Every subscriber sees all events in strictly increasing id order,
		// and so each session's events are in increasing order too.
		for si, sub := range subs {
			var prev uint64
			lastBySession := map[string]uint64{}
			for i := 0; i < total; i++ {
				e := <-sub.C
				if e.ID <= prev {
					t.Fatalf("sub %d: id %d after %d", si, e.ID, prev)
				}
				prev = e.ID
				sid, ok := session[e.ID]
				if !ok {
					t.Fatalf("sub %d: unknown id %d", si, e.ID)
				}
				if e.ID <= lastBySession[sid] {
					t.Fatalf("sub %d: session %s id %d not increasing", si, sid, e.ID)
				}
				lastBySession[sid] = e.ID
			}
			select {
			case e, open := <-sub.C:
				if open {
					t.Fatalf("sub %d: unexpected extra event %d", si, e.ID)
				}
				t.Fatalf("sub %d closed early", si)
			default:
			}
			sub.Close()
		}

		// The ring is also in increasing id order.
		var prev uint64
		for _, e := range b.Snapshot() {
			if e.ID <= prev {
				t.Fatalf("ring id %d after %d", e.ID, prev)
			}
			prev = e.ID
		}
	})
}
