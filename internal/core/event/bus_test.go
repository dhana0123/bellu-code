package event

import (
	"encoding/json"
	"sync"
	"testing"
)

func TestOrderAndRing(t *testing.T) {
	b := New()
	sub := b.Subscribe()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				b.Publish(TypeSessionUpdated, json.RawMessage(`{}`))
			}
		}()
	}
	wg.Wait()
	var prev uint64
	for i := 0; i < 800; i++ {
		e := <-sub.C
		if e.ID <= prev {
			t.Fatalf("ids not increasing: %d after %d", e.ID, prev)
		}
		prev = e.ID
	}
	if n := len(b.Snapshot()); n != RingSize-200 && n != 800 {
		t.Fatalf("ring size %d", n)
	}
	for i := 0; i < 500; i++ {
		b.Publish(TypeMCPStatus, nil)
	}
	if n := len(b.Snapshot()); n != RingSize {
		t.Fatalf("ring size %d", n)
	}
}

func TestSlowSubscriberClosed(t *testing.T) {
	b := New()
	slow := b.Subscribe()
	fast := b.Subscribe()
	for i := 0; i < SubscriberBuffer+1; i++ {
		b.Publish(TypeScanProgress, nil)
		<-fast.C
	}
	n := 0
	for range slow.C {
		n++
	}
	if n != SubscriberBuffer {
		t.Fatalf("slow got %d", n)
	}
	b.Publish(TypeScanProgress, nil)
	if _, ok := <-fast.C; !ok {
		t.Fatal("fast closed")
	}
}

func TestResume(t *testing.T) {
	b := New()
	first := b.Publish(TypeJobUpdated, nil)
	for i := 0; i < 5; i++ {
		b.Publish(TypeJobUpdated, nil)
	}
	_, r, _, ok := b.Resume(first.ID)
	if !ok || len(r) != 5 {
		t.Fatalf("ok=%v len=%d", ok, len(r))
	}
	if _, _, _, ok := b.Resume(first.ID + 1000); ok {
		t.Fatal("future id should resync")
	}
	for i := 0; i < RingSize; i++ {
		b.Publish(TypeJobUpdated, nil)
	}
	if _, _, _, ok := b.Resume(first.ID); ok {
		t.Fatal("evicted id should resync")
	}
}
