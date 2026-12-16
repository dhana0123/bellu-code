package belluscan

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"

	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

// Feature: project-scan-dashboard, Property 7: Auto_Scan_Toggle round trip
// **Validates: Requirements 4.1, 4.2**
func TestPropertyAutoScanRoundTrip(t *testing.T) {
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		base, err := os.MkdirTemp("", "autoscan")
		if err != nil {
			rt.Fatal(err)
		}
		defer os.RemoveAll(base)
		dbDir := filepath.Join(base, "db")
		if err := os.MkdirAll(dbDir, 0o755); err != nil {
			rt.Fatal(err)
		}
		db := openDB(t, dbDir, sqlitemigrations.FS)
		n := rapid.IntRange(1, 4).Draw(rt, "roots")
		paths := make([]string, n)
		model := map[string]bool{}
		s, err := OpenScanRootStore(ctx, db, nil)
		if err != nil {
			rt.Fatal(err)
		}
		for i := range paths {
			p := filepath.Join(base, "p"+string(rune('a'+i)))
			if err := os.Mkdir(p, 0o755); err != nil {
				rt.Fatal(err)
			}
			r, _, err := s.Add(ctx, p, SourceUser)
			if err != nil {
				rt.Fatal(err)
			}
			if !r.AutoScan {
				rt.Fatalf("new root %s should default to on", p)
			}
			paths[i], model[r.Path] = r.Path, true
		}
		check := func(st *ScanRootStore, label string) {
			for p, want := range model {
				got, ok := st.Get(p)
				if !ok || got.AutoScan != want {
					rt.Fatalf("%s: Get(%s)=%v,%v want %v", label, p, got.AutoScan, ok, want)
				}
			}
			for _, r := range st.List() {
				if r.AutoScan != model[r.Path] {
					rt.Fatalf("%s: List(%s)=%v want %v", label, r.Path, r.AutoScan, model[r.Path])
				}
			}
		}
		check(s, "initial")
		ops := rapid.IntRange(1, 12).Draw(rt, "ops")
		for i := 0; i < ops; i++ {
			p := paths[rapid.IntRange(0, n-1).Draw(rt, "idx")]
			on := rapid.Bool().Draw(rt, "on")
			if err := s.SetAutoScan(ctx, p, on); err != nil {
				rt.Fatal(err)
			}
			model[p] = on
			check(s, "after set")
		}
		s2, err := OpenScanRootStore(ctx, db, nil)
		if err != nil {
			rt.Fatal(err)
		}
		check(s2, "after reopen")
	}) // default 100 checks
}

func TestNewRootsDefaultAutoScanOn(t *testing.T) {
	ctx := context.Background()
	db := openDB(t, t.TempDir(), sqlitemigrations.FS)
	s, err := OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := s.Add(ctx, t.TempDir(), SourceUser)
	if err != nil || !r.AutoScan {
		t.Fatalf("default: %+v %v", r, err)
	}
	s2, _ := OpenScanRootStore(ctx, db, nil)
	if got, _ := s2.Get(r.Path); !got.AutoScan {
		t.Fatal("default not persisted")
	}
}
