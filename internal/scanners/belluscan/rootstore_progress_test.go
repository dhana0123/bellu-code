package belluscan

import (
	"fmt"
	"reflect"
	"testing"

	"pgregory.net/rapid"
)

// Feature: project-scan-dashboard, Property 18: Event retention cap and ordering
// **Validates: Requirements 6.5, 6.6, 9.3, 9.4**
func TestRetentionCapAndOrdering(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := newMemStore()
		const id = "scan"
		n := rapid.IntRange(0, 1500).Draw(t, "n")
		interleave := rapid.Bool().Draw(t, "percents")
		for i := 1; i <= n; i++ {
			if interleave && i%7 == 0 {
				s.ApplyProgress(id, pct(i%101))
			}
			if i%2 == 0 {
				s.ApplyProgress(id, fileLine(fmt.Sprint("f", i)))
			} else {
				s.ApplyProgress(id, ProgressLine{SchemaVersion: 1, Type: "event",
					Event: &ScanEventWire{Kind: EventWarning, Message: fmt.Sprint("w", i)}})
			}
		}
		if n == 0 {
			s.BeginScan(id)
		}
		keep := n
		if keep > MaxScanEvents {
			keep = MaxScanEvents
		}
		check := func(stage string) ProgressSnapshot {
			snap, ok := s.Snapshot(id, 0)
			if !ok {
				t.Fatalf("%s: snapshot missing", stage)
			}
			if len(snap.Events) != keep {
				t.Fatalf("%s: len=%d want %d", stage, len(snap.Events), keep)
			}
			for j, e := range snap.Events {
				seq := uint64(n-keep+j) + 1
				if e.Seq != seq {
					t.Fatalf("%s: event %d seq=%d want %d", stage, j, e.Seq, seq)
				}
				if e.Kind == EventFile && e.File != fmt.Sprint("f", seq) ||
					e.Kind == EventWarning && e.Message != fmt.Sprint("w", seq) {
					t.Fatalf("%s: event %d content mismatch: %+v", stage, j, e)
				}
			}
			return snap
		}
		before := check("running")

		if rapid.Bool().Draw(t, "fail") {
			summary := "err-" + rapid.StringMatching(`[a-z]{1,10}`).Draw(t, "summary")
			s.MarkScanEnded(id, StatusFailed, summary)
			s.ApplyProgress(id, fileLine("late"))
			s.ApplyProgress(id, pct(100))
			after := check("failed")
			if !after.Ended || after.FinalStatus != StatusFailed || after.Error != summary {
				t.Fatalf("end state: %+v", after)
			}
			if !reflect.DeepEqual(before.Events, after.Events) {
				t.Fatal("events changed after failed end")
			}
		}
		if rapid.Bool().Draw(t, "delete") {
			s.DeleteScan(id)
			if s.HasScan(id) {
				t.Fatal("HasScan after delete")
			}
			if _, ok := s.Snapshot(id, 0); ok {
				t.Fatal("Snapshot ok after delete")
			}
		}
	})
}
