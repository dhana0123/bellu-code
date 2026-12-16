package codegraph

// Feature: bellu-code-clean-rebuild, Property 30: Code-graph determinism
//
// For any generated repository, two builds of the same revision (one with an
// empty Code_Graph_Cache, one with a filled cache) produce the same set of
// entities and relations by id, type, attributes and endpoints, and every
// entity and relation type passes the codeschema registry checks.
//
// Validates: Requirements 14.3, 14.8

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
)

// recordEngine records the batches Build applies. Only Ingest is used.
type recordEngine struct {
	graph.Engine
	batches []batch.Batch
}

func (e *recordEngine) Ingest() graph.Ingest { return recordIngest{e} }

type recordIngest struct{ e *recordEngine }

func (i recordIngest) Apply(_ context.Context, b graph.Batch) (graph.Receipt, error) {
	i.e.batches = append(i.e.batches, b)
	return graph.Receipt{}, nil
}

// buildBatch builds the repository at root and returns the applied batch.
func buildBatch(t *rapid.T, root, dataDir string) (batch.Batch, BuildReport) {
	eng := &recordEngine{}
	rep, err := Build(context.Background(), eng, BuildRequest{Root: root, DataDir: dataDir})
	if err != nil {
		t.Fatalf("build %s: %v", root, err)
	}
	if len(eng.batches) != 1 {
		t.Fatalf("applied %d batches, want 1", len(eng.batches))
	}
	return eng.batches[0], rep
}

func writeGenRepo(t *rapid.T, r *genRepo) string {
	root, err := os.MkdirTemp("", "cg-det-")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Write(root); err != nil {
		t.Fatal(err)
	}
	return root
}

// checkSchema verifies kinds, identity attributes and relation endpoints
// against the codeschema registry.
func checkSchema(t *rapid.T, b batch.Batch) {
	decl := codeschema.Declaration()
	identKeys := map[string][]string{}
	for _, k := range decl.Kinds {
		identKeys[k.Name] = k.Identity
	}
	kindOf := map[string]string{}
	for _, e := range b.Entities {
		want, ok := identKeys[e.Type]
		if !ok {
			t.Fatalf("entity type %q is not registered", e.Type)
		}
		var got []string
		for k := range e.Identity {
			got = append(got, k)
		}
		w := slices.Clone(want)
		sort.Strings(got)
		sort.Strings(w)
		if !reflect.DeepEqual(got, w) {
			t.Fatalf("%s identity attributes %v, want %v", e.Type, got, w)
		}
		id, err := identity.Hash(e.Type, e.Identity)
		if err != nil {
			t.Fatalf("%s identity: %v", e.Type, err)
		}
		kindOf[string(id)] = e.Type
	}
	set := codeschema.NewSet()
	for _, r := range b.Relations {
		fk, ok1 := kindOf[r.From]
		tk, ok2 := kindOf[r.To]
		if !ok1 || !ok2 {
			t.Fatalf("%s relation has an endpoint outside the batch", r.Type)
		}
		if err := set.CheckRelation(r.Type, fk, tk); err != nil {
			t.Fatalf("relation check: %v", err)
		}
	}
}

// canonical renders a batch independent of the checkout location. Repo ids
// and symbol bids derive from the checkout path, so entities are keyed by
// type and path/name content. Communities derive from those ids and are left
// out.
func canonical(t *rapid.T, b batch.Batch, repoID string) []string {
	key := map[string]string{}
	var out []string
	for _, e := range b.Entities {
		if e.Type == codeschema.KindCommunity {
			continue
		}
		id, err := identity.Hash(e.Type, e.Identity)
		if err != nil {
			t.Fatal(err)
		}
		var k string
		if e.Type == codeschema.KindSymbol {
			k = fmt.Sprintf("%s|%v|%v|%v", e.Type, e.Attributes["path"], e.Attributes["symbol_kind"], e.Attributes["qualified_name"])
		} else {
			var parts []string
			for n, v := range e.Identity {
				parts = append(parts, n+"="+strings.ReplaceAll(v, repoID, "REPO"))
			}
			sort.Strings(parts)
			k = e.Type + "|" + strings.Join(parts, ",")
		}
		key[string(id)] = k
		attrs, _ := json.Marshal(e.Attributes)
		out = append(out, "E "+k+" "+string(attrs))
	}
	for _, r := range b.Relations {
		if r.Type == codeschema.RelInCommunity {
			continue
		}
		attrs, _ := json.Marshal(r.Attributes)
		out = append(out, fmt.Sprintf("R %s %s -> %s %s", r.Type, key[r.From], key[r.To], attrs))
	}
	sort.Strings(out)
	return out
}

func TestCodeGraphDeterminismProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := genRepoGen(genRepoOpts{Junk: true}).Draw(t, "repo")
		root := writeGenRepo(t, r)
		defer os.RemoveAll(root)
		data, err := os.MkdirTemp("", "cg-det-data-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(data)

		// Empty cache, then filled cache.
		cold, coldRep := buildBatch(t, root, data)
		warm, warmRep := buildBatch(t, root, data)
		if !reflect.DeepEqual(cold, warm) {
			t.Fatalf("filled-cache batch differs from empty-cache batch")
		}
		if !reflect.DeepEqual(coldRep, warmRep) {
			t.Fatalf("reports differ: %+v vs %+v", coldRep, warmRep)
		}
		// No cache at all gives the same batch too.
		none, _ := buildBatch(t, root, "")
		if !reflect.DeepEqual(cold, none) {
			t.Fatalf("uncached batch differs from cached batch")
		}
		checkSchema(t, cold)

		// The batch never holds the checkout path.
		raw, err := json.Marshal(cold)
		if err != nil {
			t.Fatal(err)
		}
		if real, err := realRoot(root); err != nil {
			t.Fatal(err)
		} else if strings.Contains(string(raw), real) || strings.Contains(string(raw), root) {
			t.Fatalf("batch contains the checkout path %s", real)
		}

		// A copy of the sources in another folder gives the same graph.
		other, err := os.MkdirTemp("", "cg-det-other-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(other)
		moved := filepath.Join(other, "elsewhere", "checkout")
		if err := os.MkdirAll(moved, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := r.Write(moved); err != nil {
			t.Fatal(err)
		}
		movedBatch, movedRep := buildBatch(t, moved, "")
		if movedRep.Revision != coldRep.Revision {
			t.Fatalf("revision depends on the checkout: %s vs %s", movedRep.Revision, coldRep.Revision)
		}
		id1, _ := RepoID(root)
		id2, _ := RepoID(moved)
		a, b := canonical(t, cold, id1), canonical(t, movedBatch, id2)
		if strings.Join(a, "\n") != strings.Join(b, "\n") {
			t.Fatalf("graph depends on the checkout folder\n--- first\n%s\n--- second\n%s", strings.Join(a, "\n"), strings.Join(b, "\n"))
		}
		checkSchema(t, movedBatch)
	})
}
