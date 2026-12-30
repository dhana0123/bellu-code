package app

import (
	"testing"
	"time"
)

func TestCoalescerCapsAndIdle(t *testing.T) {
	t0 := time.Unix(0, 0)
	c := NewCoalescer(0)
	if c.Tick(t0) {
		t.Fatal("idle tick must not render")
	}
	arm, d := c.MarkDirty(t0)
	if !arm || d != 0 {
		t.Fatalf("first dirty: arm=%v delay=%v", arm, d)
	}
	if arm, _ := c.MarkDirty(t0); arm {
		t.Fatal("second dirty while armed must not arm again")
	}
	if !c.Tick(t0) {
		t.Fatal("expected render")
	}
	arm, d = c.MarkDirty(t0.Add(5 * time.Millisecond))
	if !arm || d != 12*time.Millisecond {
		t.Fatalf("delay = %v, want 12ms", d)
	}
	// One second of dirty marks every millisecond renders at most 60 frames.
	frames := 0
	c2 := NewCoalescer(0)
	next := t0
	for ms := 0; ms < 1000; ms++ {
		now := t0.Add(time.Duration(ms) * time.Millisecond)
		if arm, d := c2.MarkDirty(now); arm {
			next = now.Add(d)
		}
		if !now.Before(next) && c2.Tick(now) {
			frames++
		}
	}
	if frames > 60 || frames < 50 {
		t.Fatalf("frames=%d, want 50..60 (17 ms spacing)", frames)
	}
}

func TestLiveness(t *testing.T) {
	t0 := time.Unix(0, 0)
	l := NewLiveness(t0, 0)
	if l.Due(t0.Add(29 * time.Second)) {
		t.Fatal("too early")
	}
	if !l.Due(t0.Add(30 * time.Second)) {
		t.Fatal("expected due")
	}
	if l.Due(t0.Add(31 * time.Second)) {
		t.Fatal("period must restart")
	}
}
