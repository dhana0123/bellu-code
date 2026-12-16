package codegraph

import (
	"fmt"
	"sort"

	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
)

// localConnection is the connection identity of every code-graph entity.
const localConnection = "local"

// CollectorName returns the collector name of the batch for repoID.
func CollectorName(repoID string) string { return "code/" + repoID }

// builtFile is a file that takes part in the graph.
type builtFile struct {
	File
	Lang  Lang
	Lines int
}

// assembleBatch builds the single Observation_Batch of a repository. Entities are
// sorted by (type, id) and relations by (type, from, to). The batch carries no
// build time and no checkout path, so equal sources at an equal revision give
// equal batches (Requirements 14.3, 14.8).
func assembleBatch(repoID, revision string, files []builtFile, res Resolution) (batch.Batch, error) {
	type ent struct {
		id string
		e  batch.Entity
	}
	var ents []ent
	known := map[string]bool{}
	add := func(kind string, identityAttrs map[string]string, attrs map[string]any) (string, error) {
		hid, err := identity.Hash(kind, identityAttrs)
		if err != nil {
			return "", fmt.Errorf("codegraph: %s identity: %w", kind, err)
		}
		id := string(hid)
		if known[id] {
			return id, nil
		}
		known[id] = true
		ents = append(ents, ent{id, batch.Entity{Type: kind, Identity: identityAttrs, Attributes: attrs}})
		return id, nil
	}

	fileIDs := map[string]string{}
	for _, f := range files {
		id, err := add(codeschema.KindFile,
			map[string]string{"connection": localConnection, "repo": repoID, "path": f.Path},
			map[string]any{"language": string(f.Lang), "sha256": f.SHA256, "lines": f.Lines})
		if err != nil {
			return batch.Batch{}, err
		}
		fileIDs[f.Path] = id
	}
	symIDs := map[string]string{}
	for _, s := range res.Symbols {
		id, err := add(codeschema.KindSymbol,
			map[string]string{"connection": localConnection, "repo": repoID, "bid": s.BID},
			map[string]any{
				"name": s.Symbol.Name, "qualified_name": s.Symbol.Qualified, "symbol_kind": s.Symbol.Kind,
				"path": s.Path, "start_line": s.Symbol.StartLine, "end_line": s.Symbol.EndLine, "revision": revision,
			})
		if err != nil {
			return batch.Batch{}, err
		}
		symIDs[s.BID] = id
	}

	pkgIDs := map[string]string{}
	endpoint := func(e Endpoint) (string, bool) {
		switch e.Kind {
		case NodeFile:
			id, ok := fileIDs[e.Path]
			return id, ok
		case NodeSymbol:
			id, ok := symIDs[e.BID]
			return id, ok
		case NodePackage:
			if e.Package == "" {
				return "", false
			}
			if id, ok := pkgIDs[e.Package]; ok {
				return id, true
			}
			id, err := add(codeschema.KindPackage,
				map[string]string{"connection": localConnection, "scope": repoID, "purl": e.Package},
				map[string]any{"name": e.Package})
			if err != nil {
				return "", false
			}
			pkgIDs[e.Package] = id
			return id, true
		}
		return "", false
	}

	type rel struct {
		r    batch.Relation
		conf Confidence
	}
	rels := map[[3]string]*rel{}
	var edges [][2]string
	addRel := func(typ, from, to string, conf Confidence, evidence string, cluster bool) {
		if from == "" || to == "" {
			return
		}
		k := [3]string{typ, from, to}
		if old, ok := rels[k]; ok {
			if old.conf == ConfInferred && conf == ConfExtracted {
				old.conf = conf
				old.r.Attributes["confidence"] = string(conf)
			}
			return
		}
		attrs := map[string]any{"confidence": string(conf)}
		if evidence != "" {
			attrs["evidence"] = evidence
		}
		rels[k] = &rel{r: batch.Relation{Type: typ, From: from, To: to, Attributes: attrs}, conf: conf}
		if cluster {
			edges = append(edges, [2]string{from, to})
		}
	}

	for _, s := range res.Symbols {
		to := symIDs[s.BID]
		if s.ParentBID != "" {
			addRel(codeschema.RelContains, symIDs[s.ParentBID], to, ConfExtracted, "", true)
		} else {
			addRel(codeschema.RelContains, fileIDs[s.Path], to, ConfExtracted, "", true)
		}
	}
	for _, r := range res.Relations {
		from, ok1 := endpoint(r.From)
		to, ok2 := endpoint(r.To)
		if !ok1 || !ok2 {
			continue
		}
		ev := ""
		if r.Line > 0 {
			ev = fmt.Sprintf("line %d", r.Line)
		}
		addRel(r.Type, from, to, r.Confidence, ev, r.To.Kind != NodePackage)
	}

	// Communities cover every file and symbol (Requirement 14.9).
	var nodes []string
	for _, id := range fileIDs {
		nodes = append(nodes, id)
	}
	for _, id := range symIDs {
		nodes = append(nodes, id)
	}
	sort.Strings(nodes)
	comm := Cluster(nodes, edges)
	sizes := map[string]int{}
	for _, n := range nodes {
		sizes[comm[n]]++
	}
	commIDs := map[string]string{}
	for _, c := range sortedStrings(sizes) {
		id, err := add(codeschema.KindCommunity,
			map[string]string{"connection": localConnection, "repo": repoID, "community_id": c, "revision": revision},
			map[string]any{"size": sizes[c]})
		if err != nil {
			return batch.Batch{}, err
		}
		commIDs[c] = id
	}
	for _, n := range nodes {
		addRel(codeschema.RelInCommunity, n, commIDs[comm[n]], ConfExtracted, "", false)
	}

	sort.Slice(ents, func(i, j int) bool {
		if ents[i].e.Type != ents[j].e.Type {
			return ents[i].e.Type < ents[j].e.Type
		}
		return ents[i].id < ents[j].id
	})
	out := batch.Batch{Collector: CollectorName(repoID)}
	for _, e := range ents {
		out.Entities = append(out.Entities, e.e)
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
	for _, k := range keys {
		out.Relations = append(out.Relations, rels[k].r)
	}
	return out, nil
}

func sortedStrings[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
