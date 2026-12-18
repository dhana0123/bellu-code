// Package event implements the in-process event bus behind the Event_Stream.
package event

import (
	"encoding/json"
	"sync"
	"sync/atomic"
)

const (
	// RingSize is the number of recent events kept for replay.
	RingSize = 1000
	// SubscriberBuffer is the per-subscriber queue capacity.
	SubscriberBuffer = 1000
)

// Event is one Event_Stream message.
type Event struct {
	ID   uint64
	Type string
	Data json.RawMessage
}

// lastID is the process-wide id counter. It is only advanced while a bus
// mutex is held, so ids are increasing in publish order per bus.
var lastID atomic.Uint64

// Subscription receives live events on C. C is closed when the subscriber is
// cancelled or when its queue overflowed.
type Subscription struct {
	C <-chan Event

	bus    *Bus
	ch     chan Event
	closed bool // guarded by bus.mu
}

// Bus fans events out to subscribers and keeps a replay ring.
type Bus struct {
	mu   sync.Mutex
	ring []Event // oldest first, at most RingSize
	subs map[*Subscription]struct{}
}

// New returns an empty bus.
func New() *Bus {
	return &Bus{subs: map[*Subscription]struct{}{}}
}

// Publish assigns the next id, stores the event in the ring and sends it to
// every subscriber without blocking. A subscriber whose queue is full is
// closed. It returns the published event.
func (b *Bus) Publish(typ string, data json.RawMessage) Event {
	observe(typ, data)
	b.mu.Lock()
	defer b.mu.Unlock()
	ev := Event{ID: lastID.Add(1), Type: typ, Data: data}
	if len(b.ring) >= RingSize {
		copy(b.ring, b.ring[1:])
		b.ring = b.ring[:RingSize-1]
	}
	b.ring = append(b.ring, ev)
	for s := range b.subs {
		select {
		case s.ch <- ev:
		default:
			b.closeLocked(s)
		}
	}
	return ev
}

// PublishEphemeral sends an event to the live subscribers only. It is not
// stored in the ring, takes no id (ID 0, so SSE writes no id: line) and is
// therefore never replayed. A subscriber whose queue is full is closed, as
// with Publish.
func (b *Bus) PublishEphemeral(typ string, data json.RawMessage) {
	observe(typ, data)
	b.mu.Lock()
	defer b.mu.Unlock()
	ev := Event{Type: typ, Data: data}
	for s := range b.subs {
		select {
		case s.ch <- ev:
		default:
			b.closeLocked(s)
		}
	}
}

// PublishEphemeralJSON marshals v and publishes it with PublishEphemeral.
// Marshal errors publish nothing.
func (b *Bus) PublishEphemeralJSON(typ string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b.PublishEphemeral(typ, raw)
	return nil
}

// PublishJSON marshals v and publishes it. Marshal errors publish nothing.
func (b *Bus) PublishJSON(typ string, v any) (Event, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return Event{}, err
	}
	return b.Publish(typ, raw), nil
}

// Subscribe registers a live subscriber.
func (b *Bus) Subscribe() *Subscription {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.subscribeLocked()
}

// Resume subscribes first, then returns the ring events with id > last, so no
// event is missed or duplicated: live events with id <= the last replayed id
// are the caller's to drop. ok is false when last is older than the ring or
// newer than the current id; no replay is returned then and the caller should
// send server.resync with oldest.
func (b *Bus) Resume(last uint64) (sub *Subscription, replay []Event, oldest uint64, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sub = b.subscribeLocked()
	cur := lastID.Load()
	if len(b.ring) > 0 {
		oldest = b.ring[0].ID
	} else {
		oldest = cur + 1
	}
	if last > cur || last+1 < oldest {
		return sub, nil, oldest, false
	}
	for _, e := range b.ring {
		if e.ID > last {
			replay = append(replay, e)
		}
	}
	return sub, replay, oldest, true
}

// Snapshot returns a copy of the ring, oldest first.
func (b *Bus) Snapshot() []Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Event(nil), b.ring...)
}

// Close cancels the subscription. It is safe to call more than once.
func (s *Subscription) Close() {
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	s.bus.closeLocked(s)
}

func (b *Bus) subscribeLocked() *Subscription {
	ch := make(chan Event, SubscriberBuffer)
	s := &Subscription{C: ch, bus: b, ch: ch}
	b.subs[s] = struct{}{}
	return s
}

func (b *Bus) closeLocked(s *Subscription) {
	if s.closed {
		return
	}
	s.closed = true
	delete(b.subs, s)
	close(s.ch)
}
