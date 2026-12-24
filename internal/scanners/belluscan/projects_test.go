package belluscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

func TestValidateDirectory(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "etc-link")
	if err := os.Symlink("/etc", link); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]string{
		"empty": "", "relative": "some/dir", "missing": filepath.Join(dir, "nope"), "file": file,
		"root": "/", "etc": "/etc", "etc child": "/etc/ssh", "etc dotdot": dir + "/../../../etc",
		"proc": "/proc/1", "sys": "/sys", "dev": "/dev", "boot": "/boot", "link into etc": link,
	} {
		_, err := ValidateDirectory(in)
		var bad *InvalidDirectoryError
		if !errors.As(err, &bad) {
			t.Errorf("%s (%q): want InvalidDirectoryError, got %v", name, in, err)
		}
	}
	got, err := ValidateDirectory(dir + "/./")
	want, _ := filepath.EvalSymlinks(dir)
	if err != nil || got != want {
		t.Fatalf("valid dir = %q, %v; want %q", got, err, want)
	}
}

type fakeJobs struct {
	mu     sync.Mutex
	jobs   map[string]scanners.Job
	calls  []string // target ids in enqueue order, one per call
	forced []bool
	done   map[string]string // target id -> final status
}

func newFakeJobs() *fakeJobs {
	return &fakeJobs{jobs: map[string]scanners.Job{}, done: map[string]string{}}
}

func (f *fakeJobs) add(k scanners.Kind, t scanners.Target, force bool) (scanners.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := scanners.Job{ID: fmt.Sprintf("j%d", len(f.jobs)), Kind: k, Target: t, Status: scanners.StatusQueued}
	f.jobs[j.ID] = j
	f.calls = append(f.calls, t.ID)
	f.forced = append(f.forced, force)
	return j, nil
}
func (f *fakeJobs) Enqueue(_ context.Context, k scanners.Kind, t scanners.Target) (scanners.Job, error) {
	return f.add(k, t, false)
}
func (f *fakeJobs) EnqueueForced(_ context.Context, k scanners.Kind, t scanners.Target) (scanners.Job, error) {
	return f.add(k, t, true)
}
func (f *fakeJobs) Get(_ context.Context, id string) (scanners.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.jobs[id]
	if s, ok := f.done[j.Target.ID]; ok {
		j.Status, j.Reason = scanners.Status(s), ""
		if s == "failed" {
			j.Reason = "scanner_error"
		}
	} else if len(f.calls) > 0 {
		j.Status = scanners.StatusRunning
	}
	return j, nil
}
func (f *fakeJobs) finish(target, status string) {
	f.mu.Lock()
	f.done[target] = status
	f.mu.Unlock()
}
func (f *fakeJobs) reset(target string) {
	f.mu.Lock()
	delete(f.done, target)
	f.mu.Unlock()
}
func (f *fakeJobs) targets() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := map[string]int{}
	for _, c := range f.calls {
		m[c]++
	}
	return m
}

func newProjects(t *testing.T, conc int, jobs *fakeJobs) (*Projects, *ScanRootStore) {
	t.Helper()
	// Kinds secret and misconfiguration: engines ai, iac, secrets. Without
	// Kind code the scan runs in one stage, so both jobs are queued at once.
	// Staged scans are tested with newStagedProjects.
	return newProjectsWith(t, conc, jobs, catFull(), scanners.KindSecret, scanners.KindMisconfiguration)
}

func newProjectsWith(t *testing.T, conc int, jobs *fakeJobs, body string, kinds ...scanners.Kind) (*Projects, *ScanRootStore) {
	t.Helper()
	bin, _ := fake(t, body)
	co := newCo(t, bin, func(o *Options) {
		o.Kinds = kinds
		o.ReuseWindow = -1
	})
	db := openDB(t, t.TempDir(), sqlitemigrations.FS)
	roots, err := OpenScanRootStore(context.Background(), db, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewProjects(context.Background(), ProjectsOptions{Roots: roots, Coord: co, Jobs: jobs, Concurrency: conc, Poll: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p, roots
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 600; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func tid(t *testing.T, root string) string {
	t.Helper()
	id, err := TargetID(root)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSubmitIdempotentSkipAndForce(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, roots := newProjects(t, 2, jobs)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := p.Submit(ctx, dir, false)
	if err != nil || first.ScanID == "" || first.Skipped {
		t.Fatalf("first = %+v, %v", first, err)
	}
	// Req 33.9 and 33.15: a second call while the scan is queued or running joins it.
	second, err := p.Submit(ctx, dir, true)
	if err != nil || second.ScanID != first.ScanID {
		t.Fatalf("second = %+v, %v; want id %s", second, err, first.ScanID)
	}
	root := first.Root
	if _, ok := roots.Get(root); !ok {
		t.Fatal("root not added to the Scan_Roots (Req 33.7)")
	}
	id := tid(t, root)
	waitFor(t, "jobs enqueued", func() bool { return jobs.targets()[id] == 2 })
	jobs.finish(id, "succeeded")
	waitFor(t, "succeeded", func() bool { r, _ := roots.Get(root); return r.Status == StatusSucceeded })
	if n := jobs.targets()[id]; n != 2 {
		t.Fatalf("jobs enqueued = %d, want 2 (one per Kind, once)", n)
	}
	// Req 33.6: unchanged content and no force skips.
	waitFor(t, "slot released", func() bool { _, ok := p.existing(root); return !ok })
	if s, err := p.Submit(ctx, dir, false); err != nil || !s.Skipped || s.ScanID != "" {
		t.Fatalf("unchanged = %+v, %v", s, err)
	}
	if n := jobs.targets()[id]; n != 2 {
		t.Fatalf("a skipped call enqueued jobs: %d", n)
	}
	// Req 33.8: force scans regardless, through the forced path.
	f, err := p.Submit(ctx, dir, true)
	if err != nil || f.Skipped || f.ScanID == first.ScanID {
		t.Fatalf("force = %+v, %v", f, err)
	}
	jobs.reset(id)
	waitFor(t, "forced jobs", func() bool { return jobs.targets()[id] == 4 })
	jobs.mu.Lock()
	forced := append([]bool(nil), jobs.forced...)
	jobs.mu.Unlock()
	if !forced[2] || !forced[3] || forced[0] || forced[1] {
		t.Fatalf("forced flags = %v", forced)
	}
	jobs.finish(id, "succeeded")
	waitFor(t, "forced done", func() bool { _, ok := p.existing(root); return !ok })
	// A changed file gives a new digest and a new scan (Req 33.7).
	time.Sleep(5 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	jobs.reset(id)
	if s, err := p.Submit(ctx, dir, false); err != nil || s.Skipped || s.ScanID == "" {
		t.Fatalf("changed = %+v, %v", s, err)
	}
	jobs.finish(id, "succeeded")
}

func TestSubmitFailedJobRecordsErrorAndKeepsDigest(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, roots := newProjects(t, 1, jobs)
	dir := t.TempDir()
	s, err := p.Submit(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	id := tid(t, s.Root)
	waitFor(t, "jobs", func() bool { return jobs.targets()[id] == 2 })
	jobs.finish(id, "failed")
	waitFor(t, "failed", func() bool { r, _ := roots.Get(s.Root); return r.Status == StatusFailed })
	r, _ := roots.Get(s.Root)
	if r.Error == "" || r.Digest != "" {
		t.Fatalf("root = %+v; want an error summary and no stored digest", r)
	}
	waitFor(t, "slot", func() bool { _, ok := p.existing(s.Root); return !ok })
	if again, err := p.Submit(ctx, dir, false); err != nil || again.Skipped {
		t.Fatalf("after failure = %+v, %v; must scan again", again, err)
	}
}

func TestProjectConcurrencyAndFIFO(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, roots := newProjects(t, 2, jobs)
	var dirs, ids []string
	for i := 0; i < 4; i++ {
		d := t.TempDir()
		s, err := p.Submit(ctx, d, false)
		if err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, s.Root)
		ids = append(ids, tid(t, s.Root))
	}
	waitFor(t, "first two running", func() bool { m := jobs.targets(); return m[ids[0]] == 2 && m[ids[1]] == 2 })
	time.Sleep(100 * time.Millisecond)
	m := jobs.targets()
	if m[ids[2]] != 0 || m[ids[3]] != 0 {
		t.Fatalf("more than 2 scans ran at once: %v", m)
	}
	if r, _ := roots.Get(dirs[2]); r.Status != StatusQueued {
		t.Fatalf("third status = %s, want queued", r.Status)
	}
	jobs.finish(ids[0], "succeeded")
	waitFor(t, "third starts", func() bool { return jobs.targets()[ids[2]] == 2 })
	if jobs.targets()[ids[3]] != 0 {
		t.Fatal("fourth started before a second slot was free: queue is not FIFO")
	}
	jobs.finish(ids[1], "succeeded")
	waitFor(t, "fourth starts", func() bool { return jobs.targets()[ids[3]] == 2 })
	jobs.finish(ids[2], "succeeded")
	jobs.finish(ids[3], "succeeded")
}

func TestSubmitQueueFullAndUnavailable(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	bin, _ := fake(t, catFull())
	var gone atomic.Bool // flipped mid-test while scan goroutines read Binary
	co := newCo(t, bin, func(o *Options) {
		o.Kinds = []scanners.Kind{scanners.KindSecret, scanners.KindCode}
		o.ReuseWindow = -1
		o.Binary = func() (string, error) {
			if gone.Load() {
				return "", errors.New("gone")
			}
			return bin, nil
		}
	})
	db := openDB(t, t.TempDir(), sqlitemigrations.FS)
	roots, err := OpenScanRootStore(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewProjects(ctx, ProjectsOptions{Roots: roots, Coord: co, Jobs: jobs, Concurrency: 1, Poll: 5 * time.Millisecond, MaxQueued: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if _, err := p.Submit(ctx, t.TempDir(), false); err != nil { // runs
		t.Fatal(err)
	}
	waitFor(t, "running", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.running == 1 && len(p.queue) == 0 })
	if _, err := p.Submit(ctx, t.TempDir(), false); err != nil { // queued
		t.Fatal(err)
	}
	if _, err := p.Submit(ctx, t.TempDir(), false); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("err = %v, want ErrQueueFull", err)
	}
	gone.Store(true)
	if _, err := p.Submit(ctx, t.TempDir(), false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if _, err := p.Submit(ctx, "/etc", false); err == nil {
		t.Fatal("/etc accepted")
	}
}

func TestNewProjectsMarksStaleRootsFailed(t *testing.T) {
	ctx := context.Background()
	db := openDB(t, t.TempDir(), sqlitemigrations.FS)
	roots, _ := OpenScanRootStore(ctx, db, nil)
	d := t.TempDir()
	if _, _, err := roots.Add(ctx, d, SourceAPI); err != nil {
		t.Fatal(err)
	}
	if err := roots.SetRun(ctx, d, RunUpdate{Status: StatusRunning, ScanID: "ps_old"}); err != nil {
		t.Fatal(err)
	}
	bin, _ := fake(t, catFull())
	p, err := NewProjects(ctx, ProjectsOptions{Roots: roots, Coord: newCo(t, bin, nil), Jobs: newFakeJobs()})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if r, _ := roots.Get(d); r.Status != StatusFailed || r.Error != "restarted" {
		t.Fatalf("root = %+v", r)
	}
}

func TestSubmitOptionsValidate(t *testing.T) {
	base := filepath.Join(t.TempDir(), "base.json")
	if err := os.WriteFile(base, []byte(`{"version":1,"stable_ids":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cases := []struct {
		name string
		o    SubmitOptions
		bad  string // field of the InvalidOptionError, "" when valid
	}{
		{"default is full", SubmitOptions{}, ""},
		{"incremental", SubmitOptions{Mode: "incremental"}, ""},
		{"diff with ref", SubmitOptions{Mode: "diff", Ref: "origin/main~2"}, ""},
		{"staged", SubmitOptions{Mode: "staged"}, ""},
		{"baseline file", SubmitOptions{Baseline: base}, ""},
		{"unknown mode", SubmitOptions{Mode: "all"}, "mode"},
		{"diff needs ref", SubmitOptions{Mode: "diff"}, "ref"},
		{"ref only with diff", SubmitOptions{Mode: "full", Ref: "main"}, "ref"},
		{"ref cannot be a flag", SubmitOptions{Mode: "diff", Ref: "--output=/tmp/x"}, "ref"},
		{"ref cannot be a range", SubmitOptions{Mode: "diff", Ref: "a..b"}, "ref"},
		{"ref cannot hold a space", SubmitOptions{Mode: "diff", Ref: "a b"}, "ref"},
		{"relative baseline", SubmitOptions{Baseline: "base.json"}, "baseline"},
		{"missing baseline", SubmitOptions{Baseline: filepath.Join(dir, "none.json")}, "baseline"},
		{"baseline directory", SubmitOptions{Baseline: dir}, "baseline"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.o.Validate()
			var bad *InvalidOptionError
			switch {
			case c.bad == "" && err != nil:
				t.Fatal(err)
			case c.bad != "" && (!errors.As(err, &bad) || bad.Field != c.bad):
				t.Fatalf("err = %v, want invalid %s", err, c.bad)
			case c.bad == "" && got.Mode == "":
				t.Fatal("mode not defaulted")
			}
		})
	}
}

func TestPartialScansAreNeverSkippedAndKeepTheDigest(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, roots := newProjects(t, 1, jobs)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := p.Submit(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	id := tid(t, first.Root)
	waitFor(t, "jobs", func() bool { return jobs.targets()[id] == 2 })
	jobs.finish(id, "succeeded")
	waitFor(t, "full done", func() bool {
		r, _ := roots.Get(first.Root)
		_, busy := p.existing(first.Root)
		return r.Status == StatusSucceeded && !busy
	})
	full, _ := roots.Get(first.Root)
	if full.Digest == "" {
		t.Fatal("full scan recorded no digest")
	}

	// Same content: an incremental scan can be skipped like a full one, a diff scan cannot.
	if s, err := p.SubmitWith(ctx, dir, SubmitOptions{Mode: ModeIncremental}); err != nil || !s.Skipped {
		t.Fatalf("incremental on unchanged content = %+v, %v", s, err)
	}
	jobs.reset(id)
	d, err := p.SubmitWith(ctx, dir, SubmitOptions{Mode: ModeDiff, Ref: "HEAD~1"})
	if err != nil || d.Skipped || d.ScanID == "" {
		t.Fatalf("diff = %+v, %v", d, err)
	}
	waitFor(t, "diff jobs", func() bool { return jobs.targets()[id] == 4 })
	jobs.mu.Lock()
	forced := append([]bool(nil), jobs.forced...)
	jobs.mu.Unlock()
	if !forced[len(forced)-1] || !forced[len(forced)-2] {
		t.Fatalf("diff jobs not forced: %v", forced)
	}
	jobs.finish(id, "succeeded")
	waitFor(t, "diff done", func() bool { _, busy := p.existing(first.Root); return !busy })
	after, _ := roots.Get(first.Root)
	if after.Digest != full.Digest {
		t.Fatalf("diff scan replaced the digest of the full scan: %q -> %q", full.Digest, after.Digest)
	}
	var sum RunSummary
	if err := json.Unmarshal(after.Report, &sum); err != nil || sum.Mode != ModeDiff || !sum.Partial {
		t.Fatalf("summary %+v, %v", sum, err)
	}
	// The next normal scan of unchanged content is still skipped, because the full digest stayed.
	if s, err := p.Submit(ctx, dir, false); err != nil || !s.Skipped {
		t.Fatalf("full after diff = %+v, %v", s, err)
	}
}

func TestSubmitRejectsBadOptionsBeforeQueueing(t *testing.T) {
	p, roots := newProjects(t, 1, newFakeJobs())
	dir := t.TempDir()
	_, err := p.SubmitWith(context.Background(), dir, SubmitOptions{Mode: "diff"})
	var bad *InvalidOptionError
	if !errors.As(err, &bad) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := roots.Get(dir); ok {
		t.Fatal("a rejected scan added the root")
	}
}

func TestOnProgressUpdatesPercentOfTheRightRoot(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, roots := newProjects(t, 2, jobs)
	a, err := p.Submit(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.Submit(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	pct := 40
	p.OnProgress(a.Root, ProgressLine{SchemaVersion: 1, Type: "progress", Percent: &pct})
	ra, _ := roots.Get(a.Root)
	rb, _ := roots.Get(b.Root)
	if ra.Percent == nil || *ra.Percent != 40 {
		t.Fatalf("root a percent = %v, want 40", ra.Percent)
	}
	if rb.Percent != nil {
		t.Fatalf("root b percent = %d, want none", *rb.Percent)
	}
	// A root with no project scan is ignored.
	p.OnProgress(t.TempDir(), ProgressLine{SchemaVersion: 1, Type: "progress", Percent: &pct})
	// Ending marks the progress ended with the final status.
	id := tid(t, a.Root)
	waitFor(t, "jobs", func() bool { return jobs.targets()[id] == 2 })
	jobs.finish(id, "failed")
	waitFor(t, "ended", func() bool {
		s, ok := roots.Snapshot(a.ScanID, 0)
		return ok && s.Ended && s.FinalStatus == StatusFailed && s.Error != ""
	})
}

func TestSubmitRecordsLastTriggeredTime(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, roots := newProjects(t, 1, jobs)
	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	p.o.Now = func() time.Time { return now }
	s, err := p.Submit(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := roots.Get(s.Root)
	if r.LastTriggeredAt == nil || !r.LastTriggeredAt.Equal(now) {
		t.Fatalf("LastTriggeredAt = %v, want %v", r.LastTriggeredAt, now)
	}
	// The value survives a reload and the end of the scan.
	id := tid(t, s.Root)
	waitFor(t, "jobs", func() bool { return jobs.targets()[id] == 2 })
	jobs.finish(id, "succeeded")
	waitFor(t, "done", func() bool { r, _ := roots.Get(s.Root); return r.Status == StatusSucceeded })
	if r, _ = roots.Get(s.Root); r.LastTriggeredAt == nil || !r.LastTriggeredAt.Equal(now) {
		t.Fatalf("after end LastTriggeredAt = %v", r.LastTriggeredAt)
	}
	re, err := OpenScanRootStore(ctx, roots.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ = re.Get(s.Root); r.LastTriggeredAt == nil || !r.LastTriggeredAt.Equal(now) {
		t.Fatalf("reloaded LastTriggeredAt = %v", r.LastTriggeredAt)
	}
}
