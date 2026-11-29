package codescan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
)

// Name is the adapter name.
const Name = "foxguard"

// Stats holds the Foxguard run counters and the duration histogram. The
// values are read with the atomic accessors; an exporter can publish them.
type Stats struct {
	RunsOK     atomic.Int64
	RunsFailed atomic.Int64
	// Duration histogram buckets in seconds: <=1, <=5, <=30, <=120, <=600, >600.
	durBuckets [6]atomic.Int64
	durSumMs   atomic.Int64
}

var durationBounds = [5]time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 120 * time.Second, 600 * time.Second}

func (s *Stats) observe(d time.Duration, ok bool) {
	if ok {
		s.RunsOK.Add(1)
	} else {
		s.RunsFailed.Add(1)
	}
	i := 0
	for i < len(durationBounds) && d > durationBounds[i] {
		i++
	}
	s.durBuckets[i].Add(1)
	s.durSumMs.Add(d.Milliseconds())
}

// DurationBuckets returns the histogram counts (non-cumulative) and the sum in milliseconds.
func (s *Stats) DurationBuckets() ([6]int64, int64) {
	var out [6]int64
	for i := range out {
		out[i] = s.durBuckets[i].Load()
	}
	return out, s.durSumMs.Load()
}

// Adapter implements scanners.Adapter for the code vulnerability scanner
// static pass.
type Adapter struct {
	opts   Options
	runner *Runner
	log    *slog.Logger
	now    func() time.Time
	stats  *Stats
	sem    chan struct{} // bounds concurrent Foxguard processes

	verifier Verifier // nil when disabled or no provider: no LLM calls
}

// sinkStore adapts a Sink to AssessmentStore.
type sinkStore struct{ out scanners.Sink }

func (s sinkStore) Save(f findings.Finding) error {
	if err := s.out.Findings([]findings.Finding{f}); err != nil {
		return err
	}
	// Mirror the saved Assessment's state into the graph (Requirement 11.9).
	state, _ := findingState(f)
	if err := s.out.Batch(StateBatch(f.ID, state)); err != nil && !errors.Is(err, scanners.ErrNoGraphIngest) {
		return s.out.ScannerError(f.ID, "warning: graph state update failed: "+redactText(err.Error()))
	}
	return nil
}
func (s sinkStore) ScannerError(input, cause string) error {
	return s.out.ScannerError(input, cause)
}

var _ scanners.Adapter = (*Adapter)(nil)

// NewAdapter returns the adapter. A nil logger uses slog.Default().
func NewAdapter(o Options, log *slog.Logger) *Adapter {
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{opts: o, runner: NewRunner(o), log: log, now: time.Now, stats: &Stats{}, sem: make(chan struct{}, max(o.Concurrency, 1))}
}

// Stats returns the adapter's run counters.
func (a *Adapter) Stats() *Stats { return a.stats }

func (*Adapter) Kind() scanners.Kind { return scanners.KindCode }

func (*Adapter) Info() scanners.Info {
	return scanners.Info{Name: Name, Version: "external", License: "MIT OR Apache-2.0"}
}

func (*Adapter) Applies(t scanners.TargetType) bool { return t == scanners.TargetRepository }

// Digest hashes the scannable repository content plus the Foxguard version
// and configuration. An unreadable file returns an error, so the job runs.
func (a *Adapter) Digest(ctx context.Context, t scanners.Target) (string, error) {
	if t.Path == "" {
		return "", errors.New("codescan: no path")
	}
	var ver string
	if bin, err := a.runner.Locate(); err == nil {
		ver = a.runner.observeVersion(ctx, bin, t.Path)
	}
	in := DigestInput{FoxguardVersion: ver, MaxFileBytes: a.opts.MaxFileBytes}
	if a.verifier != nil {
		in.VerifierModel = a.verifier.Model()
		in.VerifierPromptVersion = a.verifier.PromptVersion()
	}
	return ComputeDigest(ctx, t.Path, in)
}

// sanitize makes a cause path-relative and redacted.
func sanitize(msg, root string) string {
	if root != "" {
		if abs, err := filepath.Abs(root); err == nil {
			msg = strings.ReplaceAll(msg, abs, ".")
		}
		msg = strings.ReplaceAll(msg, root, ".")
	}
	return redactText(msg)
}

// Run executes the static pass: Foxguard, SARIF parsing, mapping and
// saving. Findings saved before a failure are kept; the caller makes no
// ResolveMissing call on a failed job.
func (a *Adapter) Run(ctx context.Context, t scanners.Target, out scanners.Sink) (err error) {
	start := time.Now()
	name := t.ID
	if name == "" {
		name = "repository"
	}
	var version string
	var nFindings, nSkipped int
	defer func() {
		a.stats.observe(time.Since(start), err == nil)
		attrs := []any{
			"target", name, "findings", nFindings, "skipped", nSkipped,
			"duration_ms", time.Since(start).Milliseconds(), "foxguard_version", version, "ok", err == nil,
		}
		if err != nil {
			a.log.Warn("code scan finished", append(attrs, "error", sanitize(err.Error(), t.Path))...)
		} else {
			a.log.Info("code scan finished", attrs...)
		}
	}()

	fail := func(cause error) error {
		if rerr := out.ScannerError(name, sanitize(cause.Error(), t.Path)); rerr != nil {
			return errors.Join(cause, rerr)
		}
		return cause
	}
	if t.Path == "" {
		return fail(fmt.Errorf("codescan: repository %q: no path to scan: %w", name, scanners.ErrTargetUnreachable))
	}

	select {
	case a.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	res, err := a.runner.Run(ctx, t.Path)
	<-a.sem
	version = res.Version
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fail(err)
	}
	for _, w := range res.Warnings {
		if rerr := out.ScannerError(name, "warning: "+w); rerr != nil {
			return rerr
		}
	}

	pr, perr := Parse(bytes.NewReader(res.SARIF))
	if perr != nil {
		return fail(fmt.Errorf("codescan: invalid SARIF output: %w", perr))
	}
	if pr.Skipped > 0 {
		nSkipped += pr.Skipped
	}

	results, sizeSkipped, countSkipped := a.applyFileLimits(t.Path, pr.Results)
	nSkipped += sizeSkipped + countSkipped

	mo := MapResults(MapOptions{AssetID: t.ID, RepoRoot: t.Path, Version: version, Now: a.now().UTC()}, results)
	nSkipped += mo.Skipped
	fs := mo.Findings

	capped := 0
	if max := a.opts.MaxFindings; max > 0 && len(fs) > max {
		sort.SliceStable(fs, func(i, j int) bool {
			if ri, rj := sevRank(fs[i].Severity), sevRank(fs[j].Severity); ri != rj {
				return ri > rj
			}
			return fs[i].ID < fs[j].ID
		})
		capped = len(fs) - max
		fs = fs[:max]
	}

	if len(fs) > 0 {
		if err := out.Findings(fs); err != nil {
			return err
		}
	}
	for _, f := range fs {
		out.Seen(f.ID)
	}
	nFindings = len(fs)

	// Graph linking. With no graph ingest nothing is written. A rejected batch
	// keeps the findings, records one error row, and is retried on the next job.
	if len(fs) > 0 {
		if gb, gerr := LinkBatch(fs, nil); gerr != nil {
			if rerr := out.ScannerError(name, "warning: graph link failed: "+sanitize(gerr.Error(), t.Path)); rerr != nil {
				return rerr
			}
		} else if berr := out.Batch(gb); berr != nil && !errors.Is(berr, scanners.ErrNoGraphIngest) {
			if rerr := out.ScannerError(name, "warning: graph link failed: "+sanitize(berr.Error(), t.Path)); rerr != nil {
				return rerr
			}
		}
	}

	// One Scanner_Error_Row per category of skip.
	rows := []string{}
	if pr.Skipped > 0 || mo.Skipped > 0 {
		rows = append(rows, fmt.Sprintf("%d result(s) skipped: unusable or incomplete SARIF results", pr.Skipped+mo.Skipped))
	}
	if sizeSkipped > 0 {
		rows = append(rows, fmt.Sprintf("%d result(s) skipped: file larger than %d bytes", sizeSkipped, a.opts.MaxFileBytes))
	}
	if countSkipped > 0 {
		rows = append(rows, fmt.Sprintf("%d result(s) skipped: more than %d files with results", countSkipped, a.opts.MaxFiles))
	}
	if capped > 0 {
		rows = append(rows, fmt.Sprintf("%d finding(s) dropped: limit of %d findings reached", capped, a.opts.MaxFindings))
	}
	for _, r := range rows {
		if err := out.ScannerError(name, r); err != nil {
			return err
		}
	}

	// Verification pass. With a nil verifier no LLM call is made.
	var vo VerifyOutcome
	if a.verifier != nil && len(fs) > 0 {
		var verr error
		vo, verr = a.verifier.Run(ctx, t.Path, fs, sinkStore{out})
		if ctx.Err() != nil {
			scanners.JobStatsFrom(ctx).Set(vo.CostUSD, vo.Reviewed, vo.Unverified, version)
			return ctx.Err()
		}
		if verr != nil {
			// The static findings are saved; the job still succeeds.
			a.log.Warn("code scan verifier failed", "target", name, "error", sanitize(verr.Error(), t.Path))
			if rerr := out.ScannerError(name, "warning: verifier failed: "+sanitize(verr.Error(), t.Path)); rerr != nil {
				return rerr
			}
		}
		if vo.StopNote != "" {
			if rerr := out.ScannerError(name, "warning: "+vo.StopNote); rerr != nil {
				return rerr
			}
		}
	}
	scanners.JobStatsFrom(ctx).Set(vo.CostUSD, vo.Reviewed, vo.Unverified, version)
	return nil
}

// applyFileLimits drops results in files over MaxFileBytes and in files past
// the MaxFiles-th distinct file. Sizes are read without following links.
func (a *Adapter) applyFileLimits(root string, in []UsableResult) (kept []UsableResult, sizeSkipped, countSkipped int) {
	const (
		accepted = iota
		tooBig
		tooMany
	)
	state := map[string]int{}
	nAccepted := 0
	for _, r := range in {
		rel, err := RelativePath(r.URI)
		if err != nil {
			kept = append(kept, r) // the mapper counts it as skipped
			continue
		}
		st, known := state[rel]
		if !known {
			st = accepted
			if a.opts.MaxFileBytes > 0 {
				if fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && fi.Size() > a.opts.MaxFileBytes {
					st = tooBig
				}
			}
			if st == accepted {
				if a.opts.MaxFiles > 0 && nAccepted >= a.opts.MaxFiles {
					st = tooMany
				} else {
					nAccepted++
				}
			}
			state[rel] = st
		}
		switch st {
		case accepted:
			kept = append(kept, r)
		case tooBig:
			sizeSkipped++
		default:
			countSkipped++
		}
	}
	return kept, sizeSkipped, countSkipped
}
