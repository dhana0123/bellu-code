package belluscan

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Feature: project-scan-dashboard, Property 6: Accepted trigger records timestamp.
//
// For any accepted trigger, reading the project's last triggered time right
// after returns the time the trigger was recorded. Joins and skips are not
// accepted triggers and leave the value unchanged.
//
// The trigger time is recorded by Projects.SubmitWith (RunUpdate.TriggeredAt
// into Root.LastTriggeredAt), so this test lives in the belluscan package.
// One Projects (fake coordinator binary, fake Jobs) is shared by all cases;
// each case uses fresh temp roots. The check count is modest because each
// accepted submission can start a coordinator process.
//
// **Validates: Requirements 3.6**
func TestTriggerTimePropertyAcceptedTriggerRecordsTimestamp(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, roots := newProjects(t, 4, jobs)
	base := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	reopened := false
	var clock atomic.Int64 // unix nanoseconds of the injected clock
	p.o.Now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	started := map[string]int{} // accepted scans per root; each enqueues 2 jobs
	finish := func(root string) {
		id, _ := TargetID(root)
		waitFor(t, "jobs", func() bool { return jobs.targets()[id] >= 2*started[root] })
		jobs.finish(id, "succeeded")
		waitFor(t, "ended", func() bool { r, _ := roots.Get(root); return r.Status == StatusSucceeded })
		jobs.reset(id)
	}

	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 3).Draw(rt, "roots")
		dirs := make([]string, n)
		for i := range dirs {
			dirs[i] = t.TempDir()
			if err := os.WriteFile(filepath.Join(dirs[i], "a.txt"), []byte("x"), 0o644); err != nil {
				rt.Fatal(err)
			}
		}
		now := base
		clock.Store(now.UnixNano())
		want := map[string]*time.Time{} // expected LastTriggeredAt by canonical root
		active := map[string]bool{}

		steps := rapid.IntRange(1, 8).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			now = now.Add(time.Duration(rapid.IntRange(1, 100000).Draw(rt, "advance_ms")) * time.Millisecond)
			clock.Store(now.UnixNano())
			d := dirs[rapid.IntRange(0, n-1).Draw(rt, "root")]
			if rapid.Bool().Draw(rt, "finish") {
				root, err := ValidateDirectory(d)
				if err != nil {
					rt.Fatal(err)
				}
				if active[root] {
					finish(root)
					active[root] = false
				}
				continue
			}
			force := rapid.Bool().Draw(rt, "force")
			s, err := p.Submit(ctx, d, force)
			if err != nil {
				rt.Fatalf("submit: %v", err)
			}
			if s.Root == "" {
				rt.Fatalf("empty root in %+v", s)
			}
			accepted := s.ScanID != "" && !s.Skipped && !active[s.Root]
			if accepted {
				tt := now.UTC()
				want[s.Root] = &tt
				active[s.Root] = true
				started[s.Root]++
			}
			r, ok := roots.Get(s.Root)
			if !ok {
				rt.Fatalf("root %s not stored", s.Root)
			}
			exp := want[s.Root]
			if exp == nil {
				if r.LastTriggeredAt != nil {
					rt.Fatalf("LastTriggeredAt = %v, want nil", r.LastTriggeredAt)
				}
				continue
			}
			if r.LastTriggeredAt == nil || !r.LastTriggeredAt.Equal(*exp) {
				rt.Fatalf("accepted=%v LastTriggeredAt = %v, want %v", accepted, r.LastTriggeredAt, exp)
			}
		}

		for root, a := range active { // leave no running scan behind
			if a {
				finish(root)
			}
		}

		// The value survives a store reopen (checked on the first case that has one).
		if !reopened {
			for root, exp := range want {
				re, err := OpenScanRootStore(ctx, roots.db, nil)
				if err != nil {
					rt.Fatal(err)
				}
				r, _ := re.Get(root)
				if r.LastTriggeredAt == nil || !r.LastTriggeredAt.Equal(*exp) {
					rt.Fatalf("reloaded LastTriggeredAt = %v, want %v", r.LastTriggeredAt, exp)
				}
				reopened = true
				break
			}
		}
	})
}
