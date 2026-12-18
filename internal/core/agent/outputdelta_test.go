package agent

import (
	"strings"
	"sync"
	"testing"
	"time"
)

type deltaSink struct {
	mu  sync.Mutex
	got []string
}

func (s *deltaSink) add(d string) { s.mu.Lock(); s.got = append(s.got, d); s.mu.Unlock() }
func (s *deltaSink) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.got...)
}

func TestDeltaCoalescerBurstIsOneEvent(t *testing.T) {
	var s deltaSink
	c := newDeltaCoalescer(outputDeltaInterval, s.add)
	for i := 0; i < 20; i++ {
		c.Add("x")
	}
	if got := s.all(); len(got) != 1 {
		t.Fatalf("burst published %d events, want 1: %q", len(got), got)
	}
	c.Close() // the remainder goes out when the command ends
	got := s.all()
	if len(got) != 2 || strings.Join(got, "") != strings.Repeat("x", 20) {
		t.Fatalf("after close: %q", got)
	}
}

func TestDeltaCoalescerTrailingFlushAfterInterval(t *testing.T) {
	var s deltaSink
	c := newDeltaCoalescer(20*time.Millisecond, s.add)
	c.Add("a")
	c.Add("b")
	c.Add("c")
	time.Sleep(120 * time.Millisecond)
	got := s.all()
	if len(got) != 2 || got[0] != "a" || got[1] != "bc" {
		t.Fatalf("got %q, want [a bc]", got)
	}
	c.Close()
}

func TestDeltaCoalescerSpacedChunksAreSeparate(t *testing.T) {
	var s deltaSink
	c := newDeltaCoalescer(20*time.Millisecond, s.add)
	for _, d := range []string{"one", "two", "three"} {
		c.Add(d)
		time.Sleep(60 * time.Millisecond)
	}
	c.Close()
	got := s.all()
	if len(got) != 3 || got[0] != "one" || got[1] != "two" || got[2] != "three" {
		t.Fatalf("got %q", got)
	}
}
