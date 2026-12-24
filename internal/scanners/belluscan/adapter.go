package belluscan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners"
	"github.com/dhana0123/bellu-code/internal/scanners/sbomstore"
)

// Name is the adapter name.
const Name = "bellu-scan"

// AdapterOptions are the optional parts of an Adapter.
type AdapterOptions struct {
	// SBOMStore receives the latest SBOM for Kind sbom. Nil skips it.
	SBOMStore *sbomstore.Store
	// Gaps persists the packages a vulnerability run could not check, per
	// asset. Nil skips persistence.
	Gaps GapStore
	Now  func() time.Time
}

// Adapter is the scanners.Adapter of one Kind. All adapters of a Coordinator
// share its runs, so one project scan feeds every enabled Kind.
type Adapter struct {
	kind scanners.Kind
	co   *Coordinator
	o    AdapterOptions

	mu      sync.Mutex
	partial map[string]bool // by target id: the last run left findings out
}

var _ scanners.Adapter = (*Adapter)(nil)

// NewAdapter returns the adapter for kind.
func NewAdapter(co *Coordinator, kind scanners.Kind, o AdapterOptions) (*Adapter, error) {
	if _, ok := kindEngines[kind]; !ok {
		return nil, fmt.Errorf("belluscan: unknown kind %q", kind)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Adapter{kind: kind, co: co, o: o}, nil
}

// NewAdapters returns one adapter per enabled Kind of the Coordinator.
func NewAdapters(co *Coordinator, o AdapterOptions) ([]scanners.Adapter, error) {
	var out []scanners.Adapter
	for _, k := range co.Kinds() {
		a, err := NewAdapter(co, k, o)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (a *Adapter) Kind() scanners.Kind { return a.kind }

// Info reports the bellu-scan and rule pack versions; "unavailable" when the
// binary cannot run.
func (a *Adapter) Info() scanners.Info {
	tool, pack, ok := a.co.Version()
	if !ok {
		tool, pack = "unavailable", ""
	}
	return scanners.Info{Name: Name, Version: tool, License: "MIT", Libraries: map[string]string{"rule_pack": pack}}
}

func (*Adapter) Applies(t scanners.TargetType) bool { return t == scanners.TargetRepository }

// noiseDirs are never part of the content digest.
var noiseDirs = map[string]bool{".git": true, "node_modules": true, "vendor": true, "target": true, ".venv": true, "__pycache__": true}

// DefaultDigestFiles caps the files a content digest reads.
const DefaultDigestFiles = 100000

// ContentDigest hashes the sorted (relative path, size, mtime ns) of the files
// under root, skipping noise directories and symlinks, and reads at most
// limit files (DefaultDigestFiles when limit <= 0). Reaching the cap still
// gives a digest; the walk order is sorted so the same files are chosen.
func ContentDigest(ctx context.Context, root string, limit int) (string, error) {
	if limit <= 0 {
		limit = DefaultDigestFiles
	}
	type ent struct {
		rel         string
		size, mtime int64
	}
	var ents []ent
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.IsDir() {
			if p != root && noiseDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if len(ents) >= limit {
			return fs.SkipAll
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		ents = append(ents, ent{filepath.ToSlash(rel), fi.Size(), fi.ModTime().UnixNano()})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].rel < ents[j].rel })
	h := sha256.New()
	for _, e := range ents {
		fmt.Fprintf(h, "%s\x00%d\x00%d\n", e.rel, e.size, e.mtime)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// Digest is the content digest of the target. The bellu-scan version is part
// of the adapter versions that skip-unchanged compares, not of this digest.
func (a *Adapter) Digest(ctx context.Context, t scanners.Target) (string, error) {
	if t.Path == "" {
		return "", errors.New("belluscan: no path")
	}
	return ContentDigest(ctx, t.Path, 0)
}

// Run takes the report of the target from the Coordinator (running bellu-scan
// unless a fresh one is shared) and applies this Kind's slice.
func (a *Adapter) Run(ctx context.Context, t scanners.Target, out scanners.Sink) error {
	name := assetName(t)
	fail := func(cause error) error {
		if rerr := out.ScannerError(name, a.co.sanitize(cause.Error(), t.Path)); rerr != nil {
			return errors.Join(cause, rerr)
		}
		return cause
	}
	if t.Path == "" {
		return fail(fmt.Errorf("belluscan: repository %q: no path to scan: %w", name, scanners.ErrTargetUnreachable))
	}
	rep, err := a.co.Scan(ctx, t.Path, false)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fail(err)
	}
	a.setPartial(t.ID, rep.PartialFor(a.kind))
	return a.Apply(ctx, t, rep, out)
}

func (a *Adapter) setPartial(id string, v bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.partial == nil {
		a.partial = map[string]bool{}
	}
	a.partial[id] = v
}

// Partial implements scanners.PartialRunner: true when the last run for t was
// a diff, staged or baseline run, so the Manager neither resolves the findings
// the report omits nor records a content digest that would make a later full
// scan look unchanged.
func (a *Adapter) Partial(t scanners.Target) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.partial[t.ID]
}

// Apply writes the slice of rep for this Kind. It fails, and writes no
// finding, when an engine of the Kind failed or was skipped, so the job's
// ResolveMissing never closes findings on partial output (Req 32.12).
func (a *Adapter) Apply(ctx context.Context, t scanners.Target, rep *Report, out scanners.Sink) error {
	name := assetName(t)
	for _, w := range rep.takeWarnings() {
		if err := out.ScannerError(name, "warning: "+w); err != nil {
			return err
		}
	}
	if a.kind == scanners.KindVulnerability {
		return a.applyVuln(ctx, t, rep, out)
	}
	s, err := rep.SliceKind(a.kind)
	if err != nil {
		var nr ErrKindNotRun
		if errors.As(err, &nr) {
			err = fmt.Errorf("%w: %v", scanners.ErrTargetUnreachable, err)
		}
		if rerr := out.ScannerError(name, err.Error()); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	if why, bad := s.Incomplete(); bad {
		err := fmt.Errorf("belluscan: %s scan incomplete: %s", a.kind, why)
		if rerr := out.ScannerError(name, a.co.sanitize(err.Error(), t.Path)); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	for _, e := range s.Engines {
		if e.Name == EngineVuln && e.UnresolvedPurls > 0 {
			if err := out.ScannerError(name, fmt.Sprintf("warning: %d package(s) could not be resolved by any advisory source", e.UnresolvedPurls)); err != nil {
				return err
			}
		}
	}
	switch a.kind {
	case scanners.KindSBOM:
		return a.applySBOM(ctx, t, s, out)
	case scanners.KindAIInventory:
		b, err := InventoryBatch(t, s)
		if err != nil {
			return err
		}
		return ignoreNoIngest(out.Batch(b))
	}
	fs := MapFindings(s, MapOptions{
		AssetID: t.ID, ToolVersion: rep.Tool.Version, RulePackVersion: rep.Tool.RulePackVersion, Now: a.o.Now().UTC(),
	})
	if len(fs) > 0 {
		if err := out.Findings(fs); err != nil {
			return err
		}
	}
	for _, f := range fs {
		out.Seen(f.ID)
	}
	if a.kind == scanners.KindCode && len(fs) > 0 {
		gb, gerr := LinkBatch(fs)
		if gerr == nil {
			gerr = out.Batch(gb)
		}
		if gerr != nil && !errors.Is(gerr, scanners.ErrNoGraphIngest) {
			if rerr := out.ScannerError(name, "warning: graph link failed: "+a.co.sanitize(gerr.Error(), t.Path)); rerr != nil {
				return rerr
			}
		}
	}
	return nil
}

func (a *Adapter) applySBOM(ctx context.Context, t scanners.Target, s Slice, out scanners.Sink) error {
	b, err := PackageBatch(t, s.Packages)
	if err != nil {
		return err
	}
	if a.o.SBOMStore != nil {
		digest, _ := a.Digest(ctx, t)
		if err := a.o.SBOMStore.Put(ctx, assetName(t), digest, SBOM(t, s.Packages)); err != nil {
			if rerr := out.ScannerError(assetName(t), err.Error()); rerr != nil {
				return errors.Join(err, rerr)
			}
			return err
		}
	}
	return ignoreNoIngest(out.Batch(b))
}

// ignoreNoIngest treats a sink without graph ingest as success: there is no
// graph to write to, and the findings and snapshots are already stored.
func ignoreNoIngest(err error) error {
	if errors.Is(err, scanners.ErrNoGraphIngest) {
		return nil
	}
	return err
}

// sanitize makes a message path-relative and redacted.
func (c *Coordinator) sanitize(msg, root string) string {
	if root != "" {
		if abs, err := filepath.Abs(root); err == nil {
			msg = strings.ReplaceAll(msg, abs, ".")
		}
		msg = strings.ReplaceAll(msg, root, ".")
	}
	return rtext(msg)
}
