package session

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Feature: onboarding-and-vuln-sources, Property 14: Setup_Progress survives restart
//
// **Validates: Requirements 2.4**
func TestPropertySetupStateSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		path := filepath.Join(dir, fmt.Sprintf("bellu-%d.db", n))
		db, err := Open(ctx, path)
		if err != nil {
			rt.Fatalf("open: %v", err)
		}
		s := NewStore(db, nil)
		tick := int64(1_000_000)
		s.now = func() time.Time { tick++; return time.UnixMilli(tick) }

		var want SetupState
		ops := rapid.SliceOfN(rapid.IntRange(0, 2), 0, 12).Draw(rt, "ops")
		for _, op := range ops {
			var got SetupState
			switch op {
			case 0:
				want.IntelSkipped = true
				got, err = s.SkipIntel(ctx)
			case 1:
				if want.FinishedAt == 0 {
					want.FinishedAt = tick + 1
				}
				got, err = s.Finish(ctx)
			default:
				if want.DismissedAt == 0 {
					want.DismissedAt = tick + 1
				}
				got, err = s.Dismiss(ctx)
			}
			if err != nil {
				rt.Fatalf("op %d: %v", op, err)
			}
			if got != want {
				rt.Fatalf("after op %d: got %+v want %+v", op, got, want)
			}
		}
		before, err := s.SetupState(ctx)
		if err != nil {
			rt.Fatalf("read: %v", err)
		}
		if err := db.Close(); err != nil {
			rt.Fatalf("close: %v", err)
		}

		db2, err := Open(ctx, path)
		if err != nil {
			rt.Fatalf("reopen: %v", err)
		}
		defer db2.Close()
		after, err := NewStore(db2, nil).SetupState(ctx)
		if err != nil {
			rt.Fatalf("read after reopen: %v", err)
		}
		if after != before || after != want {
			rt.Fatalf("after reopen %+v, before close %+v, want %+v", after, before, want)
		}
	})
}
