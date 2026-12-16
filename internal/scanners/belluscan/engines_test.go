package belluscan

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners"
)

// engineArg returns the value of --engines in the recorded argv.
func engineArg(t *testing.T, dir string) string {
	t.Helper()
	fields := strings.Fields(readFile(t, filepath.Join(dir, "argv.log")))
	for i, f := range fields {
		if f == "--engines" && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	t.Fatalf("no --engines in argv %v", fields)
	return ""
}

func TestScanWithEnginesPassesOnlyThose(t *testing.T) {
	bin, dir := fake(t, catFull())
	root := t.TempDir()
	c := newCo(t, bin, func(o *Options) { o.ReuseWindow = -1 })
	// Omitted: every engine of the enabled Kinds, as before.
	rep, err := c.ScanWith(context.Background(), root, ScanOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := engineArg(t, dir), strings.Join(EnginesForKinds(c.Kinds()), ","); got != want {
		t.Fatalf("--engines %q, want %q", got, want)
	}
	if rep.Partial() {
		t.Fatal("a scan of every engine is partial")
	}
	// A subset: only those, sorted, and the report is partial.
	rep, err = c.ScanWith(context.Background(), root, ScanOptions{Force: true, Engines: []string{"secrets", "code", "secrets"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := engineArg(t, dir); got != "code,secrets" {
		t.Fatalf("--engines %q, want code,secrets", got)
	}
	if !rep.Partial() {
		t.Fatal("an engine subset scan is not partial")
	}
	// An engine outside the enabled Kinds never runs.
	if _, err := c.ScanWith(context.Background(), root, ScanOptions{Force: true, Engines: []string{"nope"}}); err == nil {
		t.Fatal("unknown engine accepted")
	}
}

func TestKindsWithEngines(t *testing.T) {
	kinds := []scanners.Kind{scanners.KindSecret, scanners.KindCode, scanners.KindMisconfiguration}
	cases := map[string][]scanners.Kind{
		"secrets": {scanners.KindSecret},
		"crypto":  {scanners.KindCode},
		"ai":      {scanners.KindCode, scanners.KindMisconfiguration},
		"vuln":    nil,
	}
	for engine, want := range cases {
		if got := KindsWithEngines(kinds, []string{engine}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: kinds %v, want %v", engine, got, want)
		}
	}
}

func TestSubmitOptionsValidateEngines(t *testing.T) {
	for name, c := range map[string]struct {
		engines []string
		bad     bool
	}{
		"omitted": {nil, false},
		"known":   {[]string{"secrets", "code"}, false},
		"empty":   {[]string{}, true},
		"unknown": {[]string{"secrets", "--output"}, true},
	} {
		_, err := SubmitOptions{Engines: c.engines}.Validate()
		var bad *InvalidOptionError
		switch {
		case !c.bad && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.bad && (!errors.As(err, &bad) || bad.Field != "engines"):
			t.Errorf("%s: err = %v, want invalid engines", name, err)
		}
	}
}

func TestSubmitWithEnginesRunsOnlyTheirKinds(t *testing.T) {
	ctx := context.Background()
	jobs := newFakeJobs()
	// Kinds secret and code: engines ai, code, crypto, secrets.
	p, roots := newProjects(t, 1, jobs)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An engine that is not enabled is refused before anything is queued.
	_, err := p.SubmitWith(ctx, dir, SubmitOptions{Force: true, Engines: []string{"vuln"}})
	var bad *InvalidOptionError
	if !errors.As(err, &bad) || bad.Field != "engines" {
		t.Fatalf("err = %v, want invalid engines", err)
	}
	// A full scan first, so there is a digest to keep.
	first, err := p.Submit(ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	id := tid(t, first.Root)
	waitFor(t, "full jobs", func() bool { return jobs.targets()[id] == 2 })
	jobs.finish(id, "succeeded")
	waitFor(t, "full done", func() bool { _, busy := p.existing(first.Root); return !busy })
	full, _ := roots.Get(first.Root)
	// Secrets only: one job, for Kind secret, and a partial summary that keeps the digest.
	jobs.reset(id)
	s, err := p.SubmitWith(ctx, dir, SubmitOptions{Force: true, Engines: []string{"secrets"}})
	if err != nil || s.Skipped {
		t.Fatalf("subset = %+v, %v", s, err)
	}
	waitFor(t, "subset job", func() bool { return jobs.targets()[id] == 3 })
	jobs.finish(id, "succeeded")
	waitFor(t, "subset done", func() bool { _, busy := p.existing(first.Root); return !busy })
	jobs.mu.Lock()
	var kinds []scanners.Kind
	for _, j := range jobs.jobs {
		if j.ID == "j2" {
			kinds = append(kinds, j.Kind)
		}
	}
	total := len(jobs.jobs)
	jobs.mu.Unlock()
	if total != 3 || !reflect.DeepEqual(kinds, []scanners.Kind{scanners.KindSecret}) {
		t.Fatalf("subset jobs = %d %v, want one secret job", total, kinds)
	}
	after, _ := roots.Get(first.Root)
	var sum RunSummary
	if err := json.Unmarshal(after.Report, &sum); err != nil || !sum.Partial {
		t.Fatalf("summary %+v, %v; want partial", sum, err)
	}
	if after.Digest != full.Digest {
		t.Fatalf("subset scan replaced the digest: %q -> %q", full.Digest, after.Digest)
	}
	// Every enabled engine is a normal full scan, not a partial one.
	o, err := SubmitOptions{Engines: []string{"secrets", "code", "crypto", "ai"}}.withEnabled(EnginesForKinds(p.o.Coord.Kinds()))
	if err != nil || o.Engines != nil {
		t.Fatalf("all engines = %v, %v; want nil engines", o.Engines, err)
	}
}
