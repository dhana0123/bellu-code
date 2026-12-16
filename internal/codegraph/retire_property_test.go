package codegraph

// Property 35: Rebuild retires what disappeared.
//
// **Validates: Requirements 14.12**
//
// The model is the set of entity ids of the latest batch of each repository.
// After every rebuild of repository A (files deleted, added or changed) the
// live code entities of the real graph must equal the model: everything that
// is no longer in the sources is gone, everything that is still there is kept,
// the report counts exactly the retired entities, and repository B, which has
// its own collector scope, is untouched.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
)

// batchTap applies batches to the real engine and remembers the last one.
type batchTap struct {
	graph.Engine
	last graph.Batch
}

type batchTapIngest struct {
	graph.Ingest
	tap *batchTap
}

func (e *batchTap) Ingest() graph.Ingest { return batchTapIngest{e.Engine.Ingest(), e} }

func (i batchTapIngest) Apply(ctx context.Context, b graph.Batch) (graph.Receipt, error) {
	r, err := i.Ingest.Apply(ctx, b)
	if err == nil {
		i.tap.last = b
	}
	return r, err
}

// batchIDs returns the sorted entity ids of b.
func batchIDs(t *rapid.T, b graph.Batch) []string {
	var out []string
	for _, e := range b.Entities {
		id, err := identity.Hash(e.Type, e.Identity)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(id))
	}
	sort.Strings(out)
	return out
}

// batchRelKeys returns the sorted identities (type, from, to) of the relations
// of b. The receipt counts retired entities and relations together.
func batchRelKeys(b graph.Batch) []string {
	var out []string
	for _, r := range b.Relations {
		out = append(out, r.Type+"|"+r.From+"|"+r.To)
	}
	sort.Strings(out)
	return out
}

// liveCodeIDs returns the sorted ids of all code entities in the graph.
func liveCodeIDs(t *rapid.T, e graph.Engine) []string {
	var out []string
	for _, kind := range []string{codeschema.KindFile, codeschema.KindSymbol, codeschema.KindCommunity, codeschema.KindPackage} {
		cursor := ""
		for {
			pg, err := e.Query().Find(context.Background(), graph.FindQuery{
				Type:   kind,
				Paging: graph.Paging{PageSize: graph.MaxPageSize, Cursor: cursor},
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, it := range pg.Items {
				out = append(out, string(it.ID))
			}
			if pg.NextCursor == "" {
				break
			}
			cursor = pg.NextCursor
		}
	}
	sort.Strings(out)
	return out
}

func mergeSorted(a, b []string) []string {
	out := append(append([]string{}, a...), b...)
	sort.Strings(out)
	return out
}

func countMissing(from, in []string) int {
	have := map[string]bool{}
	for _, s := range in {
		have[s] = true
	}
	n := 0
	for _, s := range from {
		if !have[s] {
			n++
		}
	}
	return n
}

func TestRebuildRetiresWhatDisappearedProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ctx := context.Background()
		dirA, rmA := mkTemp(t, "codegraph-retire-a")
		defer rmA()
		dirB, rmB := mkTemp(t, "codegraph-retire-b")
		defer rmB()
		eng, closeEng := openRapidEngine(t)
		defer closeEng()
		tap := &batchTap{Engine: eng}

		repoA := genRepoGen(genRepoOpts{Junk: true, MaxFiles: 4}).Draw(t, "repoA")
		repoB := genRepoGen(genRepoOpts{MaxFiles: 3}).Draw(t, "repoB")
		if err := repoA.Write(dirA); err != nil {
			t.Fatal(err)
		}
		if err := repoB.Write(dirB); err != nil {
			t.Fatal(err)
		}
		if _, err := Build(ctx, tap, BuildRequest{Root: dirB}); err != nil {
			t.Fatalf("build B: %v", err)
		}
		idsB := batchIDs(t, tap.last)
		repA, err := Build(ctx, tap, BuildRequest{Root: dirA})
		if err != nil {
			t.Fatalf("build A: %v", err)
		}
		idsA, relsA := batchIDs(t, tap.last), batchRelKeys(tap.last)
		if repA.Retired != 0 {
			t.Fatalf("first build retired %d", repA.Retired)
		}

		srcs := repoA.Sources()
		extra := 0
		steps := rapid.IntRange(1, 5).Draw(t, "steps")
		for s := 0; s < steps; s++ {
			paths := make([]string, 0, len(srcs))
			for p := range srcs {
				paths = append(paths, p)
			}
			sort.Strings(paths)
			op := rapid.SampledFrom([]string{"delete", "deleteMany", "add", "modify", "none"}).Draw(t, "op")
			if len(paths) == 0 {
				op = "add"
			}
			switch op {
			case "delete":
				p := rapid.SampledFrom(paths).Draw(t, "path")
				rm(t, dirA, p)
				delete(srcs, p)
			case "deleteMany":
				for _, p := range paths {
					if rapid.Bool().Draw(t, "drop "+p) {
						rm(t, dirA, p)
						delete(srcs, p)
					}
				}
			case "add":
				extra++
				l := rapid.SampledFrom(genLangs).Draw(t, "lang")
				p := fmt.Sprintf("added/n%d%s", extra, genExt(l))
				content := []byte(appendedSymbol(l, extra))
				if l == LangGo {
					content = append([]byte("package added\n"), content...)
				}
				put(t, dirA, p, content)
				srcs[p] = content
			case "modify":
				p := rapid.SampledFrom(paths).Draw(t, "path")
				if DetectLang(p).Supported() && len(srcs[p]) > 0 && srcs[p][0] != 0 {
					extra++
					nc := append(append([]byte{}, srcs[p]...), []byte(appendedSymbol(DetectLang(p), extra))...)
					put(t, dirA, p, nc)
					srcs[p] = nc
				}
			}

			rep, err := Build(ctx, tap, BuildRequest{Root: dirA})
			if err != nil {
				t.Fatalf("step %d (%s): %v", s, op, err)
			}
			newA := batchIDs(t, tap.last)
			if got, want := liveCodeIDs(t, eng), mergeSorted(newA, idsB); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("step %d (%s): live entities differ from the model\n got  %d\n want %d (A %d, B %d)",
					s, op, len(got), len(want), len(newA), len(idsB))
			}
			newRels := batchRelKeys(tap.last)
			if want := countMissing(idsA, newA) + countMissing(relsA, newRels); rep.Retired != want {
				t.Fatalf("step %d (%s): retired = %d, want %d (entities and relations)", s, op, rep.Retired, want)
			}
			if rep.Entities != len(newA) {
				t.Fatalf("step %d (%s): entities = %d, want %d", s, op, rep.Entities, len(newA))
			}
			idsA, relsA = newA, newRels
		}
	})
}

func mkTemp(t *rapid.T, pattern string) (string, func()) {
	dir, err := os.MkdirTemp("", pattern)
	if err != nil {
		t.Fatal(err)
	}
	return dir, func() { os.RemoveAll(dir) }
}

func rm(t *rapid.T, dir, p string) {
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
		t.Fatal(err)
	}
}

func put(t *rapid.T, dir, p string, content []byte) {
	full := filepath.Join(dir, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// openRapidEngine opens a real graph engine that lives for one rapid case.
func openRapidEngine(t *rapid.T) (graph.Engine, func()) {
	dir, rmDir := mkTemp(t, "codegraph-retire-graph")
	e, err := graph.Open(context.Background(), graph.Config{
		Enabled: true, Dir: filepath.Join(dir, "g"),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		rmDir()
		t.Fatal(err)
	}
	return e, func() { e.Close(context.Background()); rmDir() }
}
