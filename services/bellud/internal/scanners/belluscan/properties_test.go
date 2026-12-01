package belluscan

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/bellu/bellucode/services/bellud/internal/scanners"
	sqlitemigrations "github.com/bellu/bellucode/services/bellud/migrations/sqlite"
)

var segment = rapid.StringMatching(`[a-z][a-z0-9_-]{0,8}`)

// Feature: bellu-scan, Property 48: Project scan request validation (directory part)
// **Validates: Requirements 33.3, 33.4, 33.5**
func TestPropertyValidateDirectory(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	denied := []string{"/etc", "/proc", "/sys", "/dev", "/boot"}
	links := map[string]string{}
	for i, d := range denied {
		l := filepath.Join(base, "link"+string(rune('a'+i)))
		if err := os.Symlink(d, l); err != nil {
			t.Fatal(err)
		}
		links[d] = l
	}
	rapid.Check(t, func(rt *rapid.T) {
		switch rapid.IntRange(0, 6).Draw(rt, "class") {
		case 0: // relative or empty
			in := strings.Join(rapid.SliceOfN(segment, 0, 3).Draw(rt, "rel"), "/")
			if _, err := ValidateDirectory(in); !isInvalid(err) {
				rt.Fatalf("%q accepted: %v", in, err)
			}
		case 1: // denied root or a descendant, as written
			d := rapid.SampledFrom(denied).Draw(rt, "denied")
			in := d + strings.Join(append([]string{""}, rapid.SliceOfN(segment, 0, 3).Draw(rt, "sub")...), "/")
			if _, err := ValidateDirectory(in); !isInvalid(err) {
				rt.Fatalf("%q accepted: %v", in, err)
			}
		case 2: // symlink resolving into a denied root, with optional descendant
			d := rapid.SampledFrom(denied).Draw(rt, "denied")
			in := links[d]
			if rapid.Bool().Draw(rt, "child") {
				in += "/" + segment.Draw(rt, "c")
			}
			if _, err := ValidateDirectory(in); !isInvalid(err) {
				rt.Fatalf("%q accepted: %v", in, err)
			}
		case 3: // missing path or regular file
			in := filepath.Join(base, "missing-"+segment.Draw(rt, "m"))
			if rapid.Bool().Draw(rt, "file") {
				in = file
			}
			if _, err := ValidateDirectory(in); !isInvalid(err) {
				rt.Fatalf("%q accepted: %v", in, err)
			}
		case 4: // filesystem root, however spelled
			in := "/" + strings.Repeat("/", rapid.IntRange(0, 3).Draw(rt, "n"))
			if rapid.Bool().Draw(rt, "dots") {
				in = "/./.."
			}
			if _, err := ValidateDirectory(in); !isInvalid(err) {
				rt.Fatalf("%q accepted: %v", in, err)
			}
		default: // any existing absolute directory outside the deny list
			parts := rapid.SliceOfN(segment, 0, 3).Draw(rt, "dirs")
			dir := filepath.Join(append([]string{base}, parts...)...)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				rt.Fatal(err)
			}
			got, err := ValidateDirectory(dir + "/")
			if err != nil || got != dir {
				rt.Fatalf("%q -> %q, %v", dir, got, err)
			}
		}
	})
}

func isInvalid(err error) bool {
	var bad *InvalidDirectoryError
	return errors.As(err, &bad)
}

// Feature: bellu-scan, Property 49: Project scan idempotence and single-flight
// **Validates: Requirements 33.6, 33.7, 33.8, 33.9, 33.15**
func TestPropertySubmitSingleFlight(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	p, _ := newProjects(t, 2, jobs)
	rapid.Check(t, func(rt *rapid.T) {
		dir := t.TempDir()
		root, err := ValidateDirectory(dir)
		if err != nil {
			rt.Fatal(err)
		}
		id, _ := TargetID(root)
		n := rapid.IntRange(2, 8).Draw(rt, "calls")
		force := make([]bool, n)
		force[0] = rapid.Bool().Draw(rt, "force0")
		for i := 1; i < n; i++ {
			force[i] = rapid.Bool().Draw(rt, "force")
		}
		// Concurrent calls while the scan cannot finish: one scan, one id.
		subs := make([]Submission, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range subs {
			wg.Add(1)
			go func() { defer wg.Done(); subs[i], errs[i] = p.Submit(ctx, dir, force[i]) }()
		}
		wg.Wait()
		for i, s := range subs {
			if errs[i] != nil || s.Skipped || s.ScanID == "" || s.ScanID != subs[0].ScanID {
				rt.Fatalf("call %d (force=%v) = %+v, %v; want id %s", i, force[i], s, errs[i], subs[0].ScanID)
			}
		}
		// Sequential calls while it runs join it as well.
		if s, err := p.Submit(ctx, dir, rapid.Bool().Draw(rt, "force2")); err != nil || s.ScanID != subs[0].ScanID {
			rt.Fatalf("running join = %+v, %v", s, err)
		}
		pollUntil(rt, "jobs", func() bool { return jobs.targets()[id] == 2 })
		time.Sleep(10 * time.Millisecond)
		if got := jobs.targets()[id]; got != 2 {
			rt.Fatalf("jobs enqueued = %d, want 2 (one scan)", got)
		}
		jobs.finish(id, "succeeded")
		pollUntil(rt, "slot", func() bool { _, ok := p.existing(root); return !ok })
		// After success, unchanged content without force is skipped; force scans.
		for i := 0; i < rapid.IntRange(1, 3).Draw(rt, "after"); i++ {
			if s, err := p.Submit(ctx, dir, false); err != nil || !s.Skipped || s.ScanID != "" {
				rt.Fatalf("after success = %+v, %v", s, err)
			}
		}
		if got := jobs.targets()[id]; got != 2 {
			rt.Fatalf("skipped calls enqueued jobs: %d", got)
		}
		f, err := p.Submit(ctx, dir, true)
		if err != nil || f.Skipped || f.ScanID == "" || f.ScanID == subs[0].ScanID {
			rt.Fatalf("force = %+v, %v", f, err)
		}
		pollUntil(rt, "slot after force", func() bool { _, ok := p.existing(root); return !ok })
	})
}

func pollUntil(rt *rapid.T, what string, cond func() bool) {
	for i := 0; i < 600; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	rt.Fatalf("timeout waiting for %s", what)
}

// Feature: bellu-scan, Property 50: Scan queue concurrency and order
// **Validates: Requirements 33.12**
func TestPropertyQueueConcurrencyAndOrder(t *testing.T) {
	ctx := context.Background()
	rapid.Check(t, func(rt *rapid.T) {
		conc := rapid.IntRange(1, 3).Draw(rt, "concurrency")
		n := rapid.IntRange(1, 6).Draw(rt, "scans")
		jobs := newFakeJobs()
		p, _ := newProjects(t, conc, jobs)
		var ids []string
		for i := 0; i < n; i++ {
			s, err := p.Submit(ctx, t.TempDir(), false)
			if err != nil {
				rt.Fatal(err)
			}
			id, _ := TargetID(s.Root)
			ids = append(ids, id)
		}
		started := func() []string {
			jobs.mu.Lock()
			defer jobs.mu.Unlock()
			var order []string
			seen := map[string]bool{}
			for _, c := range jobs.calls {
				if !seen[c] {
					seen[c] = true
					order = append(order, c)
				}
			}
			return order
		}
		for finished := 0; finished < n; finished++ {
			want := min(n, finished+conc)
			pollUntil(rt, "scans start", func() bool { return len(started()) >= want })
			time.Sleep(10 * time.Millisecond)
			got := started()
			if len(got) != want {
				rt.Fatalf("started %d with %d finished, want %d (concurrency %d)", len(got), finished, want, conc)
			}
			// Scans that start together may enqueue in any order; the set of
			// started scans must be the oldest `want` arrivals (FIFO).
			inPrefix := map[string]bool{}
			for _, id := range ids[:want] {
				inPrefix[id] = true
			}
			for _, g := range got {
				if !inPrefix[g] {
					rt.Fatalf("started %v, want the oldest %d of %v (queue is not FIFO)", got, want, ids)
				}
			}
			pollUntil(rt, "jobs of oldest", func() bool { return jobs.targets()[ids[finished]] == 2 })
			jobs.finish(ids[finished], "succeeded")
		}
	})
}

// Feature: bellu-scan, Property 51: Coordinator single-flight and slicing
// **Validates: Requirements 32.10**
func TestPropertyCoordinatorSingleFlightAndSlicing(t *testing.T) {
	kinds := []scanners.Kind{scanners.KindSecret, scanners.KindCode, scanners.KindSBOM, scanners.KindMisconfiguration,
		scanners.KindVulnerability, scanners.KindAIInventory}
	bin, dir := fake(t, "sleep 0.15\n"+catFull())
	co := newCo(t, bin, func(o *Options) { o.ReuseWindow = -1 })
	rapid.Check(t, func(rt *rapid.T) {
		before := strings.Count(readRuns(dir), "run")
		subset := rapid.SliceOfNDistinct(rapid.SampledFrom(kinds), 1, len(kinds), func(k scanners.Kind) string { return string(k) }).Draw(rt, "kinds")
		root := t.TempDir()
		reps := make([]*Report, len(subset))
		var wg sync.WaitGroup
		for i := range subset {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, err := co.Scan(context.Background(), root, false)
				if err != nil {
					rt.Errorf("scan: %v", err)
				}
				reps[i] = r
			}()
		}
		wg.Wait()
		if got := strings.Count(readRuns(dir), "run") - before; got != 1 {
			rt.Fatalf("bellu-scan ran %d times for %d kinds, want 1", got, len(subset))
		}
		for i, k := range subset {
			if reps[i] == nil || reps[i] != reps[0] {
				rt.Fatalf("kind %s got a different report", k)
			}
		}
		slices := reps[0].SliceAll(subset)
		for _, k := range subset {
			s, ok := slices[k]
			if !ok {
				continue // no engine of this Kind in the report
			}
			var want []string
			for _, f := range reps[0].Findings {
				if f.Kind == string(k) {
					want = append(want, f.StableID+"|"+f.RuleID)
				}
			}
			var got []string
			for _, f := range s.Findings {
				if f.Kind != string(k) {
					rt.Fatalf("kind %s slice holds a %s finding", k, f.Kind)
				}
				got = append(got, f.StableID+"|"+f.RuleID)
			}
			sort.Strings(want)
			sort.Strings(got)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				rt.Fatalf("kind %s slice = %v, want %v", k, got, want)
			}
		}
	})
}

func readRuns(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "runs.log"))
	return string(b)
}

// Feature: bellu-scan, Property 54: Scan_Root persistence
// **Validates: Requirements 33.10, 33.11**
func TestPropertyScanRootPersistence(t *testing.T) {
	ctx := context.Background()
	pool := []string{"/w/a", "/w/b", "/w/c", "/w/d", "/w/e", "/w/f"}
	rapid.Check(t, func(rt *rapid.T) {
		env := rapid.SliceOfNDistinct(rapid.SampledFrom(pool), 0, 3, func(s string) string { return s }).Draw(rt, "env")
		db := openDB(t, t.TempDir(), sqlitemigrations.FS)
		store, err := OpenScanRootStore(ctx, db, env)
		if err != nil {
			rt.Fatal(err)
		}
		isEnv := map[string]bool{}
		model := map[string]bool{}
		for _, e := range env {
			isEnv[e], model[e] = true, true
		}
		check := func(when string) {
			var want []string
			for r := range model {
				want = append(want, r)
			}
			sort.Strings(want)
			got := store.Roots()
			if strings.Join(got, ",") != strings.Join(want, ",") {
				rt.Fatalf("%s: roots %v, want %v", when, got, want)
			}
		}
		check("open")
		ops := rapid.SliceOfN(rapid.SampledFrom([]string{"add", "remove", "restart"}), 0, 25).Draw(rt, "ops")
		for i, op := range ops {
			path := rapid.SampledFrom(pool).Draw(rt, "path")
			if rapid.Bool().Draw(rt, "slash") {
				path += "/" // the same root, spelled differently
			}
			clean := strings.TrimSuffix(path, "/")
			switch op {
			case "add":
				_, isNew, err := store.Add(ctx, path, SourceAPI)
				if err != nil || isNew == model[clean] {
					rt.Fatalf("op %d add %s: new=%v err=%v, in model=%v", i, path, isNew, err, model[clean])
				}
				model[clean] = true
			case "remove":
				ok, err := store.Remove(ctx, path)
				switch {
				case isEnv[clean]:
					if !errors.Is(err, ErrEnvRoot) || ok {
						rt.Fatalf("op %d remove env root %s: %v %v", i, path, ok, err)
					}
				default:
					if err != nil || ok != model[clean] {
						rt.Fatalf("op %d remove %s: ok=%v err=%v, in model=%v", i, path, ok, err, model[clean])
					}
					delete(model, clean)
				}
			case "restart":
				if store, err = OpenScanRootStore(ctx, db, env); err != nil {
					rt.Fatal(err)
				}
			}
			check("after op " + op)
		}
	})
}

// Feature: bellu-scan, Property 52: Sandbox environment and argv hygiene (records, logs)
// **Validates: Requirements 32.2, 32.15, 32.18**
func TestPropertyKeyNeverInRecordsOrLogs(t *testing.T) {
	bin, dir := fake(t, "echo \"boom $BELLU_SCAN_BSKG_KEY\" >&2\nexit 1\n")
	var logs syncBuf
	var key atomicKey
	co := newCo(t, bin, func(o *Options) {
		o.BSKGURL = "https://bskg.example.test"
		o.BSKGKey = key.get
		o.ReuseWindow = -1
		o.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	rapid.Check(t, func(rt *rapid.T) {
		k := "sk-" + rapid.StringMatching(`[a-f0-9]{24}`).Draw(rt, "key")
		key.set(k)
		_, err := co.Scan(context.Background(), t.TempDir(), false)
		var re *RunError
		if !errors.As(err, &re) {
			rt.Fatalf("want RunError, got %v", err)
		}
		if strings.Contains(err.Error(), k) || strings.Contains(re.Msg, k) {
			rt.Fatalf("key in the stored error: %v", err)
		}
		if strings.Contains(logs.String(), k) || strings.Contains(readFileQuiet(dir, "argv.log"), k) {
			rt.Fatal("key in logs or argv")
		}
	})
}

type syncBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type atomicKey struct {
	mu sync.Mutex
	v  string
}

func (a *atomicKey) set(v string) { a.mu.Lock(); a.v = v; a.mu.Unlock() }
func (a *atomicKey) get() string  { a.mu.Lock(); defer a.mu.Unlock(); return a.v }

func readFileQuiet(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return string(b)
}
