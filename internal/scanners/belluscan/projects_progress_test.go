package belluscan

import (
	"context"
	"testing"

	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

// progressProjects returns a Projects with one active project scan for root
// whose running stage fills lo..hi of the bar.
func progressProjects(t *testing.T, root string, lo, hi int) (*Projects, *ScanRootStore, *projectScan) {
	t.Helper()
	db := openDB(t, t.TempDir(), sqlitemigrations.FS)
	roots, err := OpenScanRootStore(context.Background(), db, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := &projectScan{id: newScanID(), root: root, lo: lo, hi: hi}
	roots.BeginScan(e.id)
	p := &Projects{o: ProjectsOptions{Roots: roots}, active: map[string]*projectScan{root: e}}
	return p, roots, e
}

func sendPercent(t *testing.T, p *Projects, roots *ScanRootStore, e *projectScan, v, want int) {
	t.Helper()
	in := v
	got := p.OnProgress(e.root, ProgressLine{SchemaVersion: 1, Type: "progress", Percent: &in})
	if in != v {
		t.Fatalf("OnProgress changed the caller's percent to %d", in)
	}
	if got.Percent == nil || *got.Percent != want {
		t.Fatalf("percent %d: returned %v, want %d", v, got.Percent, want)
	}
	s, ok := roots.Snapshot(e.id, 0)
	if !ok || !s.HasPercent || s.Percent != want {
		t.Fatalf("percent %d: stored %d (has %v), want %d", v, s.Percent, s.HasPercent, want)
	}
}

func TestOnProgressMapsStagePercentIntoOneBar(t *testing.T) {
	root := t.TempDir()
	lo, hi := stageRange(0, 2)
	p, roots, e := progressProjects(t, root, lo, hi)
	sendPercent(t, p, roots, e, 100, 35)

	p.mu.Lock()
	e.lo, e.hi = stageRange(1, 2)
	p.mu.Unlock()
	sendPercent(t, p, roots, e, 0, 35)
	sendPercent(t, p, roots, e, 50, 67)
	sendPercent(t, p, roots, e, 100, 100)
}

func TestOnProgressSingleStageKeepsPercent(t *testing.T) {
	lo, hi := stageRange(0, 1)
	p, roots, e := progressProjects(t, t.TempDir(), lo, hi)
	sendPercent(t, p, roots, e, 40, 40)

	// A scan with no range set yet uses the whole bar.
	p2, roots2, e2 := progressProjects(t, t.TempDir(), 0, 0)
	sendPercent(t, p2, roots2, e2, 40, 40)
}

func TestOnProgressWithoutScanReturnsLineUnchanged(t *testing.T) {
	p, _, _ := progressProjects(t, t.TempDir(), 0, stageOneShare)
	v := 80
	got := p.OnProgress(t.TempDir(), ProgressLine{SchemaVersion: 1, Type: "progress", Percent: &v})
	if got.Percent != &v {
		t.Fatalf("line changed for a root with no project scan: %v", got.Percent)
	}
}
