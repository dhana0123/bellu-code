package belluscan

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/graph/identity"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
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
// root or one of /etc, /proc, /sys, /dev, /boot or a path inside them. The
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

// denied says why a cleaned absolute path is refused, or "" when it is fine.
func denied(p string) string {
	if p == filepath.VolumeName(p)+string(filepath.Separator) {
		return "must not be a filesystem root"
	}
	slash := filepath.ToSlash(strings.TrimPrefix(p, filepath.VolumeName(p)))
	for _, d := range deniedRoots {
		if slash == d || strings.HasPrefix(slash, d+"/") {
			return "is inside " + d + ", which is never scanned"
		}
	}
	return ""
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
	root, err := ValidateDirectory(dir)
	if err != nil {
		return Submission{}, err
	}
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
	e := &projectScan{id: newScanID(), root: root, force: force, digest: digest}
	if err := p.o.Roots.SetRun(ctx, root, RunUpdate{Status: StatusQueued, ScanID: e.id}); err != nil {
		return Submission{}, err
	}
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
	now := p.o.Now().UTC()
	st := started.UTC()
	// The write must land even while shutting down.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(p.ctx), 10*time.Second)
	defer cancel()
	_ = p.o.Roots.SetRun(ctx, e.root, RunUpdate{
		Status: status, ScanID: e.id, StartedAt: &st, EndedAt: &now, Error: msg, Digest: e.digest, Summary: sum,
	})
}

func (p *Projects) run(e *projectScan) {
	started := p.o.Now()
	st := started.UTC()
	if err := p.o.Roots.SetRun(p.ctx, e.root, RunUpdate{Status: StatusRunning, ScanID: e.id, StartedAt: &st}); err != nil {
		return // the root was removed while queued
	}
	rep, err := p.o.Coord.Scan(p.ctx, e.root, e.force)
	if err != nil {
		msg := p.o.Coord.sanitize(err.Error(), e.root)
		if p.ctx.Err() != nil {
			msg = "shutdown"
		}
		p.finish(e, started, StatusFailed, msg, nil)
		return
	}
	sum := Summarize(rep)
	tid, err := TargetID(e.root)
	if err != nil {
		p.finish(e, started, StatusFailed, err.Error(), nil)
		return
	}
	target := scanners.Target{Type: scanners.TargetRepository, ID: tid}
	var ids []string
	var problems []string
	for _, k := range p.o.Coord.Kinds() {
		enq := p.o.Jobs.Enqueue
		if e.force {
			enq = p.o.Jobs.EnqueueForced
		}
		j, err := enq(p.ctx, k, target)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", k, err))
			continue
		}
		ids = append(ids, j.ID)
	}
	problems = append(problems, p.wait(ids)...)
	switch {
	case p.ctx.Err() != nil:
		p.finish(e, started, StatusFailed, "shutdown", nil)
	case len(problems) > 0:
		p.finish(e, started, StatusFailed, p.o.Coord.sanitize(strings.Join(problems, "; "), e.root), nil)
	default:
		p.finish(e, started, StatusSucceeded, "", &sum)
	}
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
