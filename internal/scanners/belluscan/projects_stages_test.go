package belluscan

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

// recordEngines is a fake bellu-scan body that appends its --engines argument
// to engines.log, exits 2 when that argument matches failOn (a shell case
// pattern, "" for never), and prints the full report otherwise.
func recordEngines(failOn string) string {
	body := `E=""; prev=""
for a in "$@"; do
  if [ "$prev" = "--engines" ]; then E="$a"; fi
  prev="$a"
done
echo "$E" >> "$D/engines.log"
`
	if failOn != "" {
		body += `case ",$E," in ` + failOn + `) exit 2;; esac
`
	}
	return body + catFull()
}

// newStagedProjects runs scans of Kinds secret and code (engines ai, code,
// crypto, secrets), which plan two stages. It returns the directory of the
// fake binary, where engines.log is written.
func newStagedProjects(t *testing.T, jobs *fakeJobs, failOn string) (*Projects, *ScanRootStore, string) {
	t.Helper()
	p, roots := newProjectsWith(t, 1, jobs, recordEngines(failOn), scanners.KindSecret, scanners.KindCode)
	bin, err := p.o.Coord.o.Binary()
	if err != nil {
		t.Fatal(err)
	}
	return p, roots, filepath.Dir(bin)
}

func engineRuns(t *testing.T, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "engines.log"))
	if err != nil {
		return nil
	}
	return strings.Fields(string(b))
}

// stagedRoot validates a fresh directory and returns it with its target id,
// so the jobs can be finished before the scan queues them.
func stagedRoot(t *testing.T) (root, id string) {
	t.Helper()
	root, err := ValidateDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root, tid(t, root)
}

func TestProjectScanRunsTwoStages(t *testing.T) {
	jobs := newFakeJobs()
	p, roots, dir := newStagedProjects(t, jobs, "")
	root, id := stagedRoot(t)
	jobs.finish(id, "succeeded") // every job of the root ends at once
	s, err := p.Submit(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "succeeded", func() bool {
		r, _ := roots.Get(s.Root)
		_, busy := p.existing(s.Root)
		return r.Status == StatusSucceeded && !busy
	})
	runs := engineRuns(t, dir)
	if len(runs) != 2 {
		t.Fatalf("runs = %v, want two stages", runs)
	}
	if runs[0] != "ai,secrets" {
		t.Fatalf("stage 1 --engines = %q, want ai,secrets (no code, no crypto)", runs[0])
	}
	if runs[1] != "ai,code,crypto" {
		t.Fatalf("stage 2 --engines = %q, want ai,code,crypto", runs[1])
	}
	jobs.mu.Lock()
	got := []scanners.Kind{jobs.jobs["j0"].Kind, jobs.jobs["j1"].Kind}
	n := len(jobs.jobs)
	jobs.mu.Unlock()
	if n != 2 || !reflect.DeepEqual(got, []scanners.Kind{scanners.KindSecret, scanners.KindCode}) {
		t.Fatalf("jobs = %d %v, want secret then code", n, got)
	}
	// Each finding counts once, from the stage that covers its Kind: the
	// fixture has one critical secret and a medium and a high code finding.
	r, _ := roots.Get(s.Root)
	var sum RunSummary
	if err := json.Unmarshal(r.Report, &sum); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"critical": 1, "medium": 1, "high": 1}
	if !reflect.DeepEqual(sum.Severity, want) || sum.Partial || sum.Mode != ModeFull {
		t.Fatalf("summary = %+v, want severity %v, full, not partial", sum, want)
	}
	if r.Digest == "" {
		t.Fatal("a staged full scan recorded no digest")
	}
}

func TestProjectScanStageOneFailureStops(t *testing.T) {
	jobs := newFakeJobs()
	p, roots, dir := newStagedProjects(t, jobs, "*,secrets,*")
	root, id := stagedRoot(t)
	jobs.finish(id, "succeeded")
	s, err := p.Submit(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "failed", func() bool {
		r, _ := roots.Get(s.Root)
		_, busy := p.existing(s.Root)
		return r.Status == StatusFailed && !busy
	})
	if runs := engineRuns(t, dir); len(runs) != 1 {
		t.Fatalf("runs = %v, want stage 2 not run", runs)
	}
	if n := jobs.targets()[id]; n != 0 {
		t.Fatalf("jobs enqueued = %d, want none", n)
	}
	if r, _ := roots.Get(s.Root); r.Error == "" || r.Digest != "" {
		t.Fatalf("root = %+v, want an error and no digest", r)
	}
}

func TestProjectScanStageTwoFailureKeepsStageOne(t *testing.T) {
	jobs := newFakeJobs()
	p, roots, dir := newStagedProjects(t, jobs, "*,code,*")
	root, id := stagedRoot(t)
	jobs.finish(id, "succeeded")
	s, err := p.Submit(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "failed", func() bool {
		r, _ := roots.Get(s.Root)
		_, busy := p.existing(s.Root)
		return r.Status == StatusFailed && !busy
	})
	if runs := engineRuns(t, dir); len(runs) != 2 {
		t.Fatalf("runs = %v, want both stages run", runs)
	}
	jobs.mu.Lock()
	n := len(jobs.jobs)
	k := jobs.jobs["j0"].Kind
	jobs.mu.Unlock()
	if n != 1 || k != scanners.KindSecret {
		t.Fatalf("jobs = %d (first %v), want only the stage 1 secret job", n, k)
	}
	r, _ := roots.Get(s.Root)
	if r.Error == "" || r.Digest != "" {
		t.Fatalf("root = %+v, want an error and no digest", r)
	}
	// The summary written after stage 1 stays (Req 3.6).
	var sum RunSummary
	if err := json.Unmarshal(r.Report, &sum); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"critical": 1}; !reflect.DeepEqual(sum.Severity, want) {
		t.Fatalf("severity = %v, want the stage 1 counts %v", sum.Severity, want)
	}
}

// gatedEngines is recordEngines with no failure, where the run that has the
// code engine waits for the file go in the fake's directory before it reports.
// Each run reports progress 100 on fd 3 when given --progress.
func gatedEngines() string {
	return `if [ "$2" = "--help" ]; then echo "scan [OPTIONS] --progress"; exit 0; fi
E=""; prev=""; P=""
for a in "$@"; do
  if [ "$prev" = "--engines" ]; then E="$a"; fi
  if [ "$a" = "--progress" ]; then P=1; fi
  prev="$a"
done
echo "$E" >> "$D/engines.log"
case ",$E," in *,code,*)
  i=0
  while [ ! -f "$D/go" ] && [ $i -lt 500 ]; do sleep 0.02; i=$((i+1)); done;;
esac
if [ -n "$P" ]; then echo '{"schema_version":1,"type":"progress","ts":"2025-01-01T00:00:00Z","percent":100}' >&3; fi
` + catFull()
}

func TestProjectScanStageOneSummaryShowsWhileStageTwoRuns(t *testing.T) {
	jobs := newFakeJobs()
	p, roots := newProjectsWith(t, 1, jobs, gatedEngines(), scanners.KindSecret, scanners.KindCode)
	bin, err := p.o.Coord.o.Binary()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(bin)
	// Wire progress as cmd/bellu does; no scan runs yet.
	p.o.Coord.o.OnProgress = func(root string, l ProgressLine) { p.OnProgress(root, l) }
	root, id := stagedRoot(t)
	jobs.finish(id, "succeeded")
	s, err := p.Submit(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "go"), nil, 0o644) })
	// Stage 2 is blocked: the stage 1 summary shows while the root runs.
	want1 := map[string]int{"critical": 1}
	waitFor(t, "stage 1 summary while running", func() bool {
		r, _ := roots.Get(s.Root)
		var sum RunSummary
		return r.Status == StatusRunning && json.Unmarshal(r.Report, &sum) == nil && reflect.DeepEqual(sum.Severity, want1)
	})
	// Stage 2 starts after the stage 1 jobs and blocks on the go file.
	waitFor(t, "stage 2 started", func() bool { return len(engineRuns(t, dir)) == 2 })
	if r, _ := roots.Get(s.Root); r.Status != StatusRunning {
		t.Fatalf("status = %q, want running during stage 2", r.Status)
	}
	if snap, ok := roots.Snapshot(s.ScanID, 0); !ok || !snap.HasPercent || snap.Percent != stageOneShare {
		t.Fatalf("percent after stage 1 = %d (has %v), want %d", snap.Percent, snap.HasPercent, stageOneShare)
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "succeeded", func() bool {
		r, _ := roots.Get(s.Root)
		_, busy := p.existing(s.Root)
		return r.Status == StatusSucceeded && !busy
	})
	if snap, _ := roots.Snapshot(s.ScanID, 0); snap.Percent != 100 {
		t.Fatalf("final percent = %d, want 100", snap.Percent)
	}
	r, _ := roots.Get(s.Root)
	var sum RunSummary
	if err := json.Unmarshal(r.Report, &sum); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"critical": 1, "medium": 1, "high": 1}; !reflect.DeepEqual(sum.Severity, want) {
		t.Fatalf("final severity = %v, want %v", sum.Severity, want)
	}
}

func TestProjectScanStageTwoForcedDespiteReuseWindow(t *testing.T) {
	jobs := newFakeJobs()
	p, roots, dir := newStagedProjects(t, jobs, "")
	// A fresh report of the root would be shared; no scan runs yet.
	p.o.Coord.o.ReuseWindow = time.Minute
	root, id := stagedRoot(t)
	jobs.finish(id, "succeeded")
	s, err := p.Submit(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "succeeded", func() bool {
		r, _ := roots.Get(s.Root)
		_, busy := p.existing(s.Root)
		return r.Status == StatusSucceeded && !busy
	})
	if runs := engineRuns(t, dir); len(runs) != 2 || runs[1] != "ai,code,crypto" {
		t.Fatalf("runs = %v, want stage 2 run, not stage 1's report reused", runs)
	}
}
