package belluscan

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/scanners"
)

// Project scan defaults (Req 33.12).
const (
	DefaultProjectConcurrency = 2
	DefaultMaxQueued          = 256
	defaultPoll               = 250 * time.Millisecond
)

// Errors returned by Submit. ErrInvalidDirectory carries the message for the
// 400 response; the others map to 409.
var (
	ErrQueueFull = errors.New("belluscan: the project scan queue is full")
)

// InvalidDirectoryError is a rejected directory (Req 33.3 to 33.5).
type InvalidDirectoryError struct{ Msg string }

func (e *InvalidDirectoryError) Error() string { return e.Msg }

// deniedRoots are never scanned, nor anything inside them (Req 33.5).
var deniedRoots = []string{"/etc", "/proc", "/sys", "/dev", "/boot"}

// ValidateDirectory checks dir and returns the path to use as the Scan_Root:
// absolute, an existing directory, symlinks resolved, and not a filesystem
// root, the home directory or a folder above it, or one of /etc, /proc, /sys,
// /dev, /boot or a path inside them. The
// denied paths are checked before and after the symlinks are resolved, so a
// link into /etc is refused too.
func ValidateDirectory(dir string) (string, error) {
	bad := func(format string, a ...any) (string, error) {
		return "", &InvalidDirectoryError{Msg: fmt.Sprintf(format, a...)}
	}
	if strings.TrimSpace(dir) == "" || strings.ContainsRune(dir, 0) {
		return bad("directory must be a non-empty path")
	}
	if !filepath.IsAbs(dir) {
		return bad("directory must be an absolute path")
	}
	clean := filepath.Clean(dir)
	if why := denied(clean); why != "" {
		return bad("directory %s", why)
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return bad("directory does not exist")
	}
	fi, err := os.Stat(resolved)
	if err != nil || !fi.IsDir() {
		return bad("directory does not point to an existing directory")
	}
	if why := denied(resolved); why != "" {
		return bad("directory %s", why)
	}
	return resolved, nil
}

// homeDir is the user's home directory, or "" when it is unknown. A variable
// so tests can point it elsewhere.
var homeDir = func() string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return ""
	}
	return filepath.Clean(h)
}

// TooBroad reports whether p is the home directory or a folder above it.
// Such a folder holds every project, package cache and tool's data at once,
// and scanning it can exhaust the server's memory, so it is never a Scan_Root.
func TooBroad(p string) bool {
	home := homeDir()
	if home == "" {
		return false
	}
	p = filepath.Clean(p)
	if p == home {
		return true
	}
	rel, err := filepath.Rel(p, home)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// denied says why a cleaned absolute path is refused, or "" when it is fine.
func denied(p string) string {
	if p == filepath.VolumeName(p)+string(filepath.Separator) {
		return "must not be a filesystem root"
	}
	if TooBroad(p) {
		return "is the home directory or contains it; scan a project folder inside it instead"
	}
	slash := filepath.ToSlash(strings.TrimPrefix(p, filepath.VolumeName(p)))
	for _, d := range deniedRoots {
		if slash == d || strings.HasPrefix(slash, d+"/") {
			return "is inside " + d + ", which is never scanned"
		}
	}
	return ""
}

// InvalidOptionError is a rejected scan option (field is mode, ref,
// baseline or engines), a 400 with the message.
type InvalidOptionError struct{ Field, Msg string }

func (e *InvalidOptionError) Error() string { return e.Field + ": " + e.Msg }

// SubmitOptions are the options of one project scan.
type SubmitOptions struct {
	Force bool
	// Mode is full (default), incremental, diff or staged.
	Mode string
	// Ref is the git ref of Mode diff.
	Ref string
	// Baseline is the absolute path of a Baseline_File.
	Baseline string
	// Engines, when not nil, are the engines to run: a non-empty subset of the
	// enabled ones. A subset scan is partial: it never resolves findings and
	// never records a content digest. nil runs every enabled engine.
	Engines []string
}

// knownEngines are the engine names a request may name.
var knownEngines = map[string]bool{
	EngineSecrets: true, EngineSBOM: true, EngineVuln: true, EngineIaC: true,
	EngineCode: true, EngineCrypto: true, EngineAI: true,
}

// maxBaselineBytes bounds the baseline file bellud hands to bellu-scan.
const maxBaselineBytes = 16 << 20

var refRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/~^@{}+-]{0,199}$`)

// Validate normalizes the options and rejects what bellu-scan would not
// accept, before anything runs. The ref cannot start with '-' and has a
// restricted alphabet, so it cannot act as a flag (".." is refused too, so no
// revision range). The baseline must be an absolute regular file.
func (o SubmitOptions) Validate() (SubmitOptions, error) {
	bad := func(field, msg string) (SubmitOptions, error) {
		return SubmitOptions{}, &InvalidOptionError{Field: field, Msg: msg}
	}
	switch o.Mode {
	case "":
		o.Mode = ModeFull
	case ModeFull, ModeIncremental, ModeDiff, ModeStaged:
	default:
		return bad("mode", "must be one of full, incremental, diff, staged")
	}
	switch {
	case o.Mode == ModeDiff && o.Ref == "":
		return bad("ref", "is required when mode is diff")
	case o.Mode != ModeDiff && o.Ref != "":
		return bad("ref", "is only allowed when mode is diff")
	case o.Ref != "" && (!refRe.MatchString(o.Ref) || strings.Contains(o.Ref, "..")):
		return bad("ref", "is not a valid git ref")
	}
	if o.Baseline != "" {
		if strings.ContainsRune(o.Baseline, 0) || !filepath.IsAbs(o.Baseline) {
			return bad("baseline", "must be an absolute path")
		}
		resolved, err := filepath.EvalSymlinks(filepath.Clean(o.Baseline))
		if err != nil {
			return bad("baseline", "file does not exist")
		}
		fi, err := os.Stat(resolved)
		switch {
		case err != nil || !fi.Mode().IsRegular():
			return bad("baseline", "must be a regular file")
		case fi.Size() > maxBaselineBytes:
			return bad("baseline", "file is too large")
		}
		o.Baseline = resolved
	}
	if o.Engines != nil {
		if len(o.Engines) == 0 {
			return bad("engines", "must name at least one engine")
		}
		for _, e := range o.Engines {
			if !knownEngines[e] {
				return bad("engines", "unknown engine "+strconv.Quote(e))
			}
		}
	}
	return o, nil
}

// withEnabled narrows Engines to the enabled engines. An engine that is not
// enabled is an *InvalidOptionError. A choice of every enabled engine is a
// normal full scan, so Engines becomes nil.
func (o SubmitOptions) withEnabled(enabled []string) (SubmitOptions, error) {
	if o.Engines == nil {
		return o, nil
	}
	chosen, err := selectEngines(enabled, o.Engines)
	if err != nil {
		return SubmitOptions{}, &InvalidOptionError{Field: "engines", Msg: err.Error()}
	}
	if len(chosen) == len(enabled) {
		chosen = nil
	}
	o.Engines = chosen
	return o, nil
}

func (o SubmitOptions) scan() ScanOptions {
	return ScanOptions{Force: o.Force, Mode: o.Mode, Ref: o.Ref, Baseline: o.Baseline, Engines: o.Engines}
}

// Jobs is the part of the scan Manager that project scans use.
type Jobs interface {
	Enqueue(ctx context.Context, k scanners.Kind, t scanners.Target) (scanners.Job, error)
	EnqueueForced(ctx context.Context, k scanners.Kind, t scanners.Target) (scanners.Job, error)
	Get(ctx context.Context, id string) (scanners.Job, error)
}

// ProjectsOptions configures Projects.
type ProjectsOptions struct {
	Roots *ScanRootStore
	Coord *Coordinator
	Jobs  Jobs
	// Concurrency is the number of project scans that run at once (default 2).
	Concurrency int
	// MaxQueued bounds the queued project scans (default 256).
	MaxQueued int
	// Poll is how often a running project scan looks at its jobs.
	Poll time.Duration
	// Digest overrides ContentDigest (tests).
	Digest func(ctx context.Context, root string) (string, error)
	Now    func() time.Time
}

// Submission is the answer of Submit.
type Submission struct {
	// ScanID identifies the project scan (new or the one already queued or
	// running for the root). Empty when Skipped.
	ScanID  string
	Root    string
	Skipped bool
}

type projectScan struct {
	id     string
	root   string
	force  bool
	digest string
	opts   SubmitOptions
	// lo and hi are the part of the bar the running stage fills, guarded by
	// Projects.mu. hi == 0 means the whole bar (0..100).
	lo, hi int
}

// stageOneShare is the percent of the bar the first (fast) stage of a staged
// scan fills; the second stage fills the rest.
const stageOneShare = 35

// stageRange returns the part of the bar that stage i of n fills.
func stageRange(i, n int) (lo, hi int) {
	if n <= 1 {
		return 0, 100
	}
	if i == 0 {
		return 0, stageOneShare
	}
	// The stages after the first split the rest evenly.
	rest := n - 1
	span := 100 - stageOneShare
	lo = stageOneShare + (i-1)*span/rest
	hi = stageOneShare + i*span/rest
	return lo, hi
}

// Projects runs project scans: one bellu-scan run per root, then one job per
// enabled Kind. At most Concurrency scans run at once, the rest wait in
// arrival order, and a root has at most one scan queued or running.
type Projects struct {
	o   ProjectsOptions
	ctx context.Context
	end context.CancelFunc
	wg  sync.WaitGroup

	mu      sync.Mutex
	active  map[string]*projectScan // by root, queued or running
	queue   []*projectScan
	running int
}

// NewProjects returns the service. Roots left queued or running by a previous
// process are marked failed (restarted), since their scans are gone.
func NewProjects(ctx context.Context, o ProjectsOptions) (*Projects, error) {
	if o.Roots == nil || o.Coord == nil || o.Jobs == nil {
		return nil, errors.New("belluscan: Roots, Coord and Jobs are required")
	}
	if o.Concurrency <= 0 {
		o.Concurrency = DefaultProjectConcurrency
	}
	if o.MaxQueued <= 0 {
		o.MaxQueued = DefaultMaxQueued
	}
	if o.Poll <= 0 {
		o.Poll = defaultPoll
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Digest == nil {
		o.Digest = func(ctx context.Context, root string) (string, error) { return ContentDigest(ctx, root, 0) }
	}
	p := &Projects{o: o, active: map[string]*projectScan{}}
	p.ctx, p.end = context.WithCancel(ctx)
	for _, r := range o.Roots.List() {
		if r.Status == StatusQueued || r.Status == StatusRunning {
			now := o.Now()
			_ = o.Roots.SetRun(ctx, r.Path, RunUpdate{Status: StatusFailed, ScanID: r.ScanID, StartedAt: r.StartedAt, EndedAt: &now, Error: "restarted"})
		}
	}
	return p, nil
}

// Close cancels the running scans and waits for them.
func (p *Projects) Close() {
	p.end()
	p.wg.Wait()
}

// Concurrency returns the number of scans that run at once.
func (p *Projects) Concurrency() int { return p.o.Concurrency }

// Submit starts, joins or skips the scan of dir (Req 33.6 to 33.9, 33.15).
// A *InvalidDirectoryError means a 400,
// ErrUnavailable means bellu-scan cannot run, ErrQueueFull a full queue.
func (p *Projects) Submit(ctx context.Context, dir string, force bool) (Submission, error) {
	return p.SubmitWith(ctx, dir, SubmitOptions{Force: force})
}

// SubmitWith is Submit with scan options. A diff, staged or baseline scan
// covers part of the project, so it is never skipped on an equal content
// digest and never records one. An *InvalidOptionError means a 400.
func (p *Projects) SubmitWith(ctx context.Context, dir string, opts SubmitOptions) (Submission, error) {
	root, err := ValidateDirectory(dir)
	if err != nil {
		return Submission{}, err
	}
	opts, err = opts.Validate()
	if err != nil {
		return Submission{}, err
	}
	opts, err = opts.withEnabled(EnginesForKinds(p.o.Coord.Kinds()))
	if err != nil {
		return Submission{}, err
	}
	force := opts.Force || opts.scan().Partial()
	opts.Force = force
	if err := p.o.Coord.Available(); err != nil {
		return Submission{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if s, ok := p.existing(root); ok {
		return s, nil
	}
	digest, err := p.o.Digest(ctx, root)
	if err != nil {
		return Submission{}, fmt.Errorf("belluscan: digest of %s: %w", root, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.active[root]; e != nil { // another call won the race
		return Submission{ScanID: e.id, Root: root}, nil
	}
	if cur, ok := p.o.Roots.Get(root); ok && !force && cur.Digest != "" && cur.Digest == digest {
		return Submission{Root: root, Skipped: true}, nil
	}
	if len(p.queue) >= p.o.MaxQueued {
		return Submission{}, ErrQueueFull
	}
	if _, _, err := p.o.Roots.Add(ctx, root, SourceAPI); err != nil {
		return Submission{}, err
	}
	e := &projectScan{id: newScanID(), root: root, force: force, digest: digest, opts: opts}
	trig := p.o.Now().UTC()
	if err := p.o.Roots.SetRun(ctx, root, RunUpdate{Status: StatusQueued, ScanID: e.id, TriggeredAt: &trig}); err != nil {
		return Submission{}, err
	}
	p.o.Roots.BeginScan(e.id)
	p.active[root] = e
	p.queue = append(p.queue, e)
	p.pumpLocked()
	return Submission{ScanID: e.id, Root: root}, nil
}

func (p *Projects) existing(root string) (Submission, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.active[root]; e != nil {
		return Submission{ScanID: e.id, Root: root}, true
	}
	return Submission{}, false
}

func newScanID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "ps_" + hex.EncodeToString(b)
}

// pumpLocked starts queued scans while a slot is free, in arrival order.
func (p *Projects) pumpLocked() {
	for p.running < p.o.Concurrency && len(p.queue) > 0 && p.ctx.Err() == nil {
		e := p.queue[0]
		p.queue = p.queue[1:]
		p.running++
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.run(e)
			p.mu.Lock()
			delete(p.active, e.root)
			p.running--
			p.pumpLocked()
			p.mu.Unlock()
		}()
	}
}

// TargetID is the repository target id of a root, the same identity the
// findings and the graph use.
func TargetID(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	h, err := identity.Hash("repository", map[string]string{"path": abs})
	return string(h), err
}

func (p *Projects) finish(e *projectScan, started time.Time, status, msg string, sum *RunSummary) {
	digest := e.digest
	if e.opts.scan().Partial() {
		// A partial scan does not say the content was scanned: keep the digest
		// of the last full scan so the next one is not skipped.
		digest = ""
		if cur, ok := p.o.Roots.Get(e.root); ok {
			digest = cur.Digest
		}
	}
	now := p.o.Now().UTC()
	st := started.UTC()
	// The write must land even while shutting down.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(p.ctx), 10*time.Second)
	defer cancel()
	_ = p.o.Roots.SetRun(ctx, e.root, RunUpdate{
		Status: status, ScanID: e.id, StartedAt: &st, EndedAt: &now, Error: msg, Digest: digest, Summary: sum,
	})
	p.o.Roots.MarkScanEnded(e.id, status, msg)
}

// OnProgress is the Options.OnProgress of the Coordinator. The Coordinator
// reports progress under the root path; this maps it to the project scan
// queued or running for that root and records it in the store. Lines for a
// root with no project scan (adapter-driven scans) are ignored.
//
// A percent is mapped into the range of the running stage, so a staged scan
// shows one bar from 0 to 100. The mapped line is returned for publishing;
// with no project scan the line is returned unchanged.
func (p *Projects) OnProgress(root string, line ProgressLine) ProgressLine {
	p.mu.Lock()
	e := p.active[root]
	var lo, hi int
	if e != nil {
		lo, hi = e.lo, e.hi
	}
	p.mu.Unlock()
	if e == nil {
		return line
	}
	if hi == 0 {
		hi = 100
	}
	if line.Percent != nil {
		v := min(max(*line.Percent, 0), 100)
		mapped := lo + v*(hi-lo)/100
		line.Percent = &mapped
	}
	p.o.Roots.ApplyProgress(e.id, line)
	return line
}

func (p *Projects) run(e *projectScan) {
	started := p.o.Now()
	st := started.UTC()
	if err := p.o.Roots.SetRun(p.ctx, e.root, RunUpdate{Status: StatusRunning, ScanID: e.id, StartedAt: &st}); err != nil {
		p.o.Roots.MarkScanEnded(e.id, StatusFailed, "root removed")
		return // the root was removed while queued
	}
	kinds := p.o.Coord.Kinds()
	engines := e.opts.Engines
	if len(engines) > 0 {
		// Only the Kinds the chosen engines feed have a slice in the report.
		kinds = KindsWithEngines(kinds, engines)
	} else {
		engines = EnginesForKinds(kinds)
	}
	tid, err := TargetID(e.root)
	if err != nil {
		p.finish(e, started, StatusFailed, err.Error(), nil)
		return
	}
	target := scanners.Target{Type: scanners.TargetRepository, ID: tid}
	stages := planStages(kinds, engines)
	// One stage runs as before: one bellu-scan run with the scan options and
	// jobs for every Kind.
	staged := len(stages) > 1
	if !staged {
		stages[0].Kinds = kinds
	}
	reps := make([]*Report, 0, len(stages))
	for i, sg := range stages {
		opts := e.opts.scan()
		if staged {
			opts.Engines = sg.Engines
			opts.Covers = sg.Kinds
			opts.Subset = len(e.opts.Engines) > 0
			if i > 0 {
				// Never reuse the report of the stage before (Req 3.3).
				opts.Force = true
			}
		}
		lo, hi := stageRange(i, len(stages))
		p.mu.Lock()
		e.lo, e.hi = lo, hi
		p.mu.Unlock()
		rep, err := p.o.Coord.ScanWith(p.ctx, e.root, opts)
		if err != nil {
			// A failed stage ends the scan; the findings stored by the stages
			// before stay, and so does their summary (Req 3.5, 3.6).
			msg := p.o.Coord.sanitize(err.Error(), e.root)
			if p.ctx.Err() != nil {
				msg = "shutdown"
			}
			p.finish(e, started, StatusFailed, msg, nil)
			return
		}
		reps = append(reps, rep)
		if i < len(stages)-1 {
			// The counts of this stage show while the next one runs, before the
			// jobs' events make the browser refresh (Req 5.1).
			sum := summarizeStages(stages[:i+1], reps, e.opts)
			if err := p.o.Roots.SetRun(p.ctx, e.root, RunUpdate{Status: StatusRunning, ScanID: e.id, StartedAt: &st, Summary: &sum}); err != nil && p.ctx.Err() == nil {
				p.finish(e, started, StatusFailed, p.o.Coord.sanitize(err.Error(), e.root), nil)
				return
			}
		}
		if problems := p.runJobs(sg.Kinds, target, e.force); len(problems) > 0 || p.ctx.Err() != nil {
			msg := "shutdown"
			if p.ctx.Err() == nil {
				msg = p.o.Coord.sanitize(strings.Join(problems, "; "), e.root)
			}
			p.finish(e, started, StatusFailed, msg, nil)
			return
		}
	}
	var sum RunSummary
	if staged {
		sum = summarizeStages(stages, reps, e.opts)
	} else {
		sum = Summarize(reps[0])
		sum.Baseline = e.opts.Baseline != ""
	}
	p.finish(e, started, StatusSucceeded, "", &sum)
}

// runJobs enqueues one job per Kind for target and waits for them. It returns
// one problem per job that could not be queued or did not succeed.
func (p *Projects) runJobs(kinds []scanners.Kind, target scanners.Target, force bool) []string {
	var ids, problems []string
	for _, k := range kinds {
		enq := p.o.Jobs.Enqueue
		if force {
			enq = p.o.Jobs.EnqueueForced
		}
		j, err := enq(p.ctx, k, target)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", k, err))
			continue
		}
		ids = append(ids, j.ID)
	}
	return append(problems, p.wait(ids)...)
}

// summarizeStages merges the reports of the stages run so far into one
// RunSummary: tool versions from the last report; engine statuses by name, a
// failed status winning, else the later stage; severity counted per stage
// for the findings of its covered Kinds only, so each finding counts once;
// warnings (skipped files included) without exact duplicates. Mode and
// partial follow the scan options of the whole scan.
func summarizeStages(stages []stage, reps []*Report, opts SubmitOptions) RunSummary {
	so := opts.scan()
	s := RunSummary{Severity: map[string]int{}, Mode: so.Mode, Partial: so.Partial(), Baseline: opts.Baseline != ""}
	if s.Mode == "" {
		s.Mode = ModeFull
	}
	pos := map[string]int{}   // index in s.Engines by name
	own := map[string]bool{}  // the entry comes from a stage that ran the engine
	seen := map[string]bool{} // warnings already listed
	for i, rep := range reps {
		if rep == nil {
			continue
		}
		s.ToolVersion, s.RulePackVersion = rep.Tool.Version, rep.Tool.RulePackVersion
		ran := map[string]bool{} // engines of this stage
		covered := map[string]bool{}
		if i < len(stages) {
			for _, e := range stages[i].Engines {
				ran[e] = true
			}
			for _, k := range stages[i].Kinds {
				covered[string(k)] = true
			}
		}
		for _, e := range rep.Engines {
			j, ok := pos[e.Name]
			switch {
			case !ok:
				pos[e.Name] = len(s.Engines)
				s.Engines = append(s.Engines, e)
				own[e.Name] = ran[e.Name]
			case !ran[e.Name]:
				// The stage did not run the engine; its entry says nothing new.
				continue
			case !own[e.Name] || s.Engines[j].Status != "failed":
				s.Engines[j] = e
				own[e.Name] = true
			default:
				// An earlier failed entry wins over this one.
				continue
			}
			if e.Name == EngineVuln {
				// The vuln data source follows the stored vuln entry.
				s.DataSource, s.UnresolvedPurls = e.DataSource, e.UnresolvedPurls
			}
		}
		for _, f := range rep.Findings {
			if covered[f.Kind] {
				s.Severity[f.Severity]++
			}
		}
		for _, w := range rep.warningLines() {
			if !seen[w] {
				seen[w] = true
				s.Warnings = append(s.Warnings, w)
			}
		}
	}
	return s
}

// wait polls the jobs until all ended and returns one problem per job that did
// not succeed.
func (p *Projects) wait(ids []string) []string {
	var problems []string
	for _, id := range ids {
		for {
			j, err := p.o.Jobs.Get(p.ctx, id)
			if err != nil {
				if p.ctx.Err() == nil {
					problems = append(problems, fmt.Sprintf("job %s: %v", id, err))
				}
				break
			}
			if done, bad := jobEnded(j); done {
				if bad != "" {
					problems = append(problems, bad)
				}
				break
			}
			select {
			case <-p.ctx.Done():
				return problems
			case <-time.After(p.o.Poll):
			}
		}
	}
	return problems
}

func jobEnded(j scanners.Job) (done bool, problem string) {
	switch j.Status {
	case scanners.StatusSucceeded, scanners.StatusSkippedUnchanged:
		return true, ""
	case scanners.StatusFailed, scanners.StatusCancelled:
		r := j.Reason
		if r == "" {
			r = string(j.Status)
		}
		return true, fmt.Sprintf("%s: %s", j.Kind, r)
	}
	return false, ""
}
