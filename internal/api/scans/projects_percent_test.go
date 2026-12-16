package scans

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

// Feature: project-scan-dashboard, Property 19: Project list surfaces percentage
// Validates: Requirements 6.7
func TestProjectListPercentProperty(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := belluscan.OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := rootsHandler(Deps{Roots: store, Progress: store, Projects: &fakeProjects{}})
	base := t.TempDir()
	iter := 0

	rapid.Check(t, func(rt *rapid.T) {
		iter++
		type spec struct {
			path    string
			want    *int
			started bool
		}
		n := rapid.IntRange(1, 5).Draw(rt, "roots")
		specs := map[string]*spec{}
		for i := 0; i < n; i++ {
			dir, err := os.MkdirTemp(base, "r")
			if err != nil {
				rt.Fatal(err)
			}
			root, _, err := store.Add(ctx, dir, belluscan.SourceUser)
			if err != nil {
				rt.Fatal(err)
			}
			sp := &spec{path: root.Path}
			specs[root.Path] = sp
			mode := rapid.IntRange(0, 3).Draw(rt, "mode") // 0 never scanned, 1 no progress yet, 2 running, 3 ended
			if mode == 0 {
				continue
			}
			scanID := fmt.Sprintf("ps_%d_%d", iter, i)
			now := time.Now()
			status := belluscan.StatusRunning
			if err := store.SetRun(ctx, root.Path, belluscan.RunUpdate{Status: status, ScanID: scanID, StartedAt: &now, TriggeredAt: &now}); err != nil {
				rt.Fatal(err)
			}
			store.BeginScan(scanID)
			if mode == 1 {
				continue
			}
			vals := rapid.SliceOfN(rapid.IntRange(0, 100), 1, 20).Draw(rt, "percents")
			max := -1
			for _, v := range vals {
				v := v
				store.ApplyProgress(scanID, belluscan.ProgressLine{SchemaVersion: 1, Type: "progress", Percent: &v})
				if v > max {
					max = v
				}
			}
			sp.want = &max
			if mode == 3 {
				store.MarkScanEnded(scanID, belluscan.StatusSucceeded, "")
				end := time.Now()
				if err := store.SetRun(ctx, root.Path, belluscan.RunUpdate{Status: belluscan.StatusSucceeded, ScanID: scanID, StartedAt: &now, EndedAt: &end}); err != nil {
					rt.Fatal(err)
				}
			}
		}

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/experimental/scans/projects", nil))
		if rec.Code != 200 {
			rt.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		var page struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			rt.Fatal(err)
		}
		seen := 0
		for _, it := range page.Items {
			var p string
			_ = json.Unmarshal(it["path"], &p)
			sp, ok := specs[p]
			if !ok {
				continue // roots from earlier iterations
			}
			seen++
			raw, has := it["percent"]
			switch {
			case sp.want == nil && has:
				rt.Fatalf("%s: unexpected percent %s", p, raw)
			case sp.want != nil && !has:
				rt.Fatalf("%s: percent missing, want %d", p, *sp.want)
			case sp.want != nil:
				var got int
				if err := json.Unmarshal(raw, &got); err != nil || got != *sp.want {
					rt.Fatalf("%s: percent %s, want %d", p, raw, *sp.want)
				}
			}
		}
		if seen != len(specs) {
			rt.Fatalf("list returned %d of %d roots", seen, len(specs))
		}
	})
}
