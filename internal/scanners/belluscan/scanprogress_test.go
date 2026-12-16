package belluscan

import (
	"fmt"
	"sync"
	"testing"
)

func pct(n int) ProgressLine {
	return ProgressLine{SchemaVersion: 1, Type: "progress", Percent: &n}
}

func fileLine(p string) ProgressLine {
	return ProgressLine{SchemaVersion: 1, Type: "event", Event: &ScanEventWire{Kind: EventFile, Path: p}}
}

func newMemStore() *ScanRootStore {
	return &ScanRootStore{roots: map[string]Root{}, subs: map[int]func(Event){}, prog: map[string]*ScanProgress{}}
}

func TestRingEvictionAndSeq(t *testing.T) {
	s := newMemStore()
	for i := 1; i <= MaxScanEvents+50; i++ {
		s.ApplyProgress("a", fileLine(fmt.Sprint("f", i)))
	}
	snap, ok := s.Snapshot("a", 0)
	if !ok || len(snap.Events) != MaxScanEvents {
		t.Fatalf("len=%d ok=%v", len(snap.Events), ok)
	}
	if snap.Events[0].Seq != 51 || snap.Events[len(snap.Events)-1].Seq != MaxScanEvents+50 {
		t.Fatalf("seq range %d..%d", snap.Events[0].Seq, snap.Events[len(snap.Events)-1].Seq)
	}
	for i := 1; i < len(snap.Events); i++ {
		if snap.Events[i].Seq != snap.Events[i-1].Seq+1 {
			t.Fatal("seq not contiguous")
		}
	}
	after, _ := s.Snapshot("a", MaxScanEvents+45)
	if len(after.Events) != 5 {
		t.Fatalf("cursor events=%d", len(after.Events))
	}
}

func TestPercentMonotonicEnginesAndEnd(t *testing.T) {
	s := newMemStore()
	s.ApplyProgress("a", pct(40))
	s.ApplyProgress("a", pct(10))
	s.ApplyProgress("a", ProgressLine{SchemaVersion: 1, Type: "event", Event: &ScanEventWire{Kind: EventEngineStart, Engine: "sast"}})
	s.ApplyProgress("a", ProgressLine{SchemaVersion: 1, Type: "event", Event: &ScanEventWire{Kind: EventEngineEnd, Engine: "sast", Status: "skipped", Message: "no files"}})
	s.roots["/r"] = Root{Path: "/r", ScanID: "a"}
	if r, _ := s.Get("/r"); r.Percent == nil || *r.Percent != 40 {
		t.Fatalf("root percent %v", r.Percent)
	}
	s.MarkScanEnded("a", StatusFailed, "boom")
	s.ApplyProgress("a", pct(90))
	snap, _ := s.Snapshot("a", 0)
	if snap.Percent != 40 || !snap.Ended || snap.FinalStatus != StatusFailed || snap.Error != "boom" || len(snap.Events) != 2 {
		t.Fatalf("%+v", snap)
	}
	if len(snap.Engines) != 1 || snap.Engines[0].Status != "skipped" || snap.Engines[0].Reason != "no files" {
		t.Fatalf("%+v", snap.Engines)
	}
	s.DeleteScan("a")
	if _, ok := s.Snapshot("a", 0); ok {
		t.Fatal("still present")
	}
	if r, _ := s.Get("/r"); r.Percent != nil {
		t.Fatal("percent after delete")
	}
}

func TestSubscribeCancelAndSlow(t *testing.T) {
	s := newMemStore()
	s.BeginScan("a")
	ch, cancel, ok := s.SubscribeProgress("a")
	if !ok {
		t.Fatal("unknown")
	}
	s.ApplyProgress("a", fileLine("x"))
	if it := <-ch; it.Event == nil || it.Event.Seq != 1 {
		t.Fatalf("%+v", it)
	}
	cancel()
	cancel()
	if _, open := <-ch; open {
		t.Fatal("channel open after cancel")
	}
	// slow subscriber is dropped without blocking the producer
	slow, _, _ := s.SubscribeProgress("a")
	for i := 0; i < subBuffer+10; i++ {
		s.ApplyProgress("a", fileLine("y"))
	}
	n := 0
	for range slow {
		n++
	}
	if n != subBuffer {
		t.Fatalf("n=%d", n)
	}
	// done item then close
	fin, _, _ := s.SubscribeProgress("a")
	s.MarkScanEnded("a", StatusSucceeded, "")
	if it := <-fin; it.Done == nil || *it.Done != StatusSucceeded {
		t.Fatalf("%+v", it)
	}
	if _, open := <-fin; open {
		t.Fatal("open")
	}
	if _, _, _, ok := s.SubscribeScan("zz", 0); ok {
		t.Fatal("unknown scan ok")
	}
}

func TestProgressRace(t *testing.T) {
	s := newMemStore()
	s.BeginScan("a")
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ch, cancel, _ := s.SubscribeProgress("a")
			defer cancel()
			for j := 0; j < 50; j++ {
				select {
				case <-ch:
				default:
				}
				s.Snapshot("a", 0)
			}
		}()
	}
	for i := 0; i < 300; i++ {
		s.ApplyProgress("a", fileLine("f"))
	}
	wg.Wait()
}
