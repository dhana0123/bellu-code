// Package codelink links findings and dependencies to the Bellu_Code_Graph
// (Requirements 14.14, 14.15). After a code-graph build or a findings
// projector run, Link writes one Observation_Batch named codelink/<repo_id>
// holding only relations:
//
//   - affects: finding → code_file, and finding → the innermost code_symbol
//     whose line range holds the evidence line (smallest range, then id order);
//   - imports: code_file → dependency, for each file whose resolved imports
//     name the dependency's package.
//
// The batch is a full observation of its collector, so links that no longer
// hold are retired. Link reads the graph and the findings store only. It makes
// no network request and starts no process.
package codelink

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
)

const (
	localConnection = "local"
	kindDependency  = "dependency"
	pageSize        = 500
)

// CollectorName returns the collector name of the link batch for repoID.
func CollectorName(repoID string) string { return "codelink/" + repoID }

// FindingSource lists findings. *findings.Store implements it.
type FindingSource interface {
	List(ctx context.Context, q findings.ListQuery) (findings.Page[findings.Finding], error)
}

// Request describes one link run.
type Request struct {
	// Root is the repository checkout the code graph was built from.
	Root string
}

// Report counts what one run wrote.
type Report struct {
	RepoID string
	// Affects counts finding→file and finding→symbol relations; Imports counts
	// file→dependency relations; Retired counts relations the run removed.
	Affects, Imports, Retired int
}

// Link computes the links of the repository at req.Root and applies them as
// one batch. A repository without code entities yields an empty batch, which
// retires earlier links. A read error returns before anything is applied.
func Link(ctx context.Context, eng graph.Engine, src FindingSource, req Request) (Report, error) {
	var rep Report
	if eng == nil {
		return rep, errors.New("codelink: no graph engine")
	}
	root, err := realRoot(req.Root)
	if err != nil {
		return rep, err
	}
	repoID, err := codegraph.RepoID(root)
	if err != nil {
		return rep, err
	}
	rep.RepoID = repoID
	q := eng.Query()

	files, err := loadFiles(ctx, q, repoID)
	if err != nil {
		return rep, err
	}
	rels := map[[3]string]batch.Relation{}
	add := func(typ, from, to string) bool {
		k := [3]string{typ, from, to}
		if _, ok := rels[k]; ok {
			return false
		}
		rels[k] = batch.Relation{Type: typ, From: from, To: to,
			Attributes: map[string]any{"confidence": "extracted"}}
		return true
	}

	if len(files) > 0 && src != nil {
		n, err := linkFindings(ctx, q, src, repoID, root, files, add)
		if err != nil {
			return rep, err
		}
		rep.Affects = n
	}
	if len(files) > 0 {
		n, err := linkDependencies(ctx, q, repoID, root, add)
		if err != nil {
			return rep, err
		}
		rep.Imports = n
	}

	keys := make([][3]string, 0, len(rels))
	for k := range rels {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		for x := 0; x < 3; x++ {
			if keys[i][x] != keys[j][x] {
				return keys[i][x] < keys[j][x]
			}
		}
		return false
	})
	b := batch.Batch{Collector: CollectorName(repoID)}
	for _, k := range keys {
		b.Relations = append(b.Relations, rels[k])
	}
	if err := ctx.Err(); err != nil {
		return rep, err
	}
	receipt, err := eng.Ingest().Apply(ctx, b)
	if err != nil {
		return rep, fmt.Errorf("codelink: apply batch: %w", err)
	}
	rep.Retired = receipt.Removed
	return rep, nil
}

// fileInfo is a code_file of the repository with the symbols defined in it.
type fileInfo struct {
	id      string
	symbols []symbolInfo
}

type symbolInfo struct {
	id         string
	start, end int
}

// loadFiles maps repository-relative path to its code_file and symbols.
func loadFiles(ctx context.Context, q graph.Query, repoID string) (map[string]*fileInfo, error) {
	files := map[string]*fileInfo{}
	err := eachEntity(ctx, q, codeschema.KindFile, map[string]string{"repo": repoID}, func(e graph.Entity) {
		if p, _ := e.Attributes["path"].(string); p != "" {
			files[p] = &fileInfo{id: string(e.ID)}
		}
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return files, nil
	}
	err = eachEntity(ctx, q, codeschema.KindSymbol, map[string]string{"repo": repoID}, func(e graph.Entity) {
		p, _ := e.Attributes["path"].(string)
		f := files[p]
		if f == nil {
			return
		}
		start, ok1 := toInt(e.Attributes["start_line"])
		end, ok2 := toInt(e.Attributes["end_line"])
		if !ok1 || !ok2 || end < start {
			return
		}
		f.symbols = append(f.symbols, symbolInfo{id: string(e.ID), start: start, end: end})
	})
	return files, err
}

func eachEntity(ctx context.Context, q graph.Query, kind string, attrs map[string]string, fn func(graph.Entity)) error {
	cursor := ""
	for {
		page, err := q.Find(ctx, graph.FindQuery{Type: kind, Attributes: attrs,
			Paging: graph.Paging{PageSize: pageSize, Cursor: cursor}})
		if err != nil {
			return fmt.Errorf("codelink: find %s: %w", kind, err)
		}
		for _, e := range page.Items {
			fn(e)
		}
		if page.NextCursor == "" {
			return nil
		}
		cursor = page.NextCursor
	}
}

// innermost returns the symbol with the smallest range holding line, ties
// broken by id order; "" when none holds it.
func innermost(syms []symbolInfo, line int) string {
	best := -1
	for i, s := range syms {
		if line < s.start || line > s.end {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		b := syms[best]
		size, bsize := s.end-s.start, b.end-b.start
		if size < bsize || (size == bsize && s.id < b.id) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return syms[best].id
}

func linkFindings(ctx context.Context, q graph.Query, src FindingSource, repoID, root string,
	files map[string]*fileInfo, add func(typ, from, to string) bool) (int, error) {
	n := 0
	live := map[string]bool{}
	cursor := ""
	for {
		page, err := src.List(ctx, findings.ListQuery{
			Statuses: []findings.Status{findings.StatusOpen, findings.StatusInProgress},
			Limit:    findings.MaxBatch, Cursor: cursor,
		})
		if err != nil {
			return n, fmt.Errorf("codelink: list findings: %w", err)
		}
		for _, f := range page.Items {
			var fid string
			for _, ev := range f.Evidence {
				if ev.Kind != "file" {
					continue
				}
				fi := files[relPath(root, ev.Ref)]
				if fi == nil {
					continue
				}
				if fid == "" {
					h, err := identity.Hash(codeschema.KindFinding, map[string]string{"id": f.ID})
					if err != nil {
						return n, err
					}
					fid = string(h)
				}
				ok, seen := live[fid]
				if !seen {
					// The projector leaves out findings whose asset is gone, so
					// only link findings that are in the graph.
					if _, err := q.Entity(ctx, graph.EntityID(fid), nil); err == nil {
						ok = true
					} else if !errors.Is(err, graph.ErrNotFound) {
						return n, fmt.Errorf("codelink: finding %s: %w", f.ID, err)
					}
					live[fid] = ok
				}
				if !ok {
					break
				}
				if add(codeschema.RelAffects, fid, fi.id) {
					n++
				}
				if ev.Line > 0 {
					if sym := innermost(fi.symbols, ev.Line); sym != "" && add(codeschema.RelAffects, fid, sym) {
						n++
					}
				}
			}
		}
		if page.NextCursor == "" {
			return n, nil
		}
		cursor = page.NextCursor
	}
}

// linkDependencies links each file that imports a package of the repository to
// every dependency entity of the repository that names the same package.
func linkDependencies(ctx context.Context, q graph.Query, repoID, root string,
	add func(typ, from, to string) bool) (int, error) {
	deps := map[string][]string{} // package name -> dependency entity ids
	for _, repo := range []string{root, repoID} {
		err := eachEntity(ctx, q, kindDependency, map[string]string{"repo": repo}, func(e graph.Entity) {
			if name, _ := e.Attributes["name"].(string); name != "" {
				deps[name] = append(deps[name], string(e.ID))
			}
		})
		if err != nil {
			return 0, err
		}
	}
	if len(deps) == 0 {
		return 0, nil
	}
	n := 0
	var pkgs []graph.Entity
	if err := eachEntity(ctx, q, codeschema.KindPackage, map[string]string{"scope": repoID}, func(e graph.Entity) {
		pkgs = append(pkgs, e)
	}); err != nil {
		return 0, err
	}
	for _, pkg := range pkgs {
		name, _ := pkg.Attributes["name"].(string)
		if name == "" {
			name, _ = pkg.Attributes["purl"].(string)
		}
		ids := deps[name]
		if len(ids) == 0 {
			continue
		}
		cursor := ""
		for {
			page, err := q.Neighbors(ctx, pkg.ID, graph.NeighborOpts{
				Direction: graph.DirIn, RelationType: codeschema.RelImports,
				Paging: graph.Paging{PageSize: pageSize, Cursor: cursor},
			})
			if err != nil {
				return n, fmt.Errorf("codelink: imports of %s: %w", name, err)
			}
			for _, edge := range page.Items {
				for _, dep := range ids {
					if add(codeschema.RelImports, string(edge.From), dep) {
						n++
					}
				}
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
	}
	return n, nil
}

// relPath turns an evidence ref into a slash path relative to root. An
// absolute ref outside root, or one that climbs out of it, returns "".
func relPath(root, ref string) string {
	if ref == "" {
		return ""
	}
	p := filepath.Clean(filepath.FromSlash(ref))
	if filepath.IsAbs(p) {
		r, err := filepath.Rel(root, p)
		if err != nil {
			return ""
		}
		p = r
	}
	if p == "." || p == ".." || strings.HasPrefix(p, ".."+string(filepath.Separator)) {
		return ""
	}
	return filepath.ToSlash(p)
}

func realRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("codelink: resolve %s: %w", root, err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("codelink: resolve %s: %w", root, err)
	}
	return filepath.Clean(real), nil
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(x)
		return n, err == nil
	}
	return 0, false
}
