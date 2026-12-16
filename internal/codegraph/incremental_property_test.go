package codegraph

// Property 31: Incremental build equals full build.
//
// **Validates: Requirements 14.10, 14.11**
//
// The model is "a full build of the current tree with no cache". The system
// under test is a long-lived build that reuses the Code_Graph_Cache across a
// random sequence of edits. After every edit both must apply the same batch
// and report the same outcome, and files whose content did not change must not
// be extracted again.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/graph"
)

// recordingEngine keeps the batches handed to Apply.
type recordingEngine struct {
	graph.Engine
	batches []graph.Batch
}

type recordingIngest struct{ e *recordingEngine }

func (e *recordingEngine) Ingest() graph.Ingest { return recordingIngest{e} }

func (r recordingIngest) Apply(_ context.Context, b graph.Batch) (graph.Receipt, error) {
	r.e.batches = append(r.e.batches, b)
	return graph.Receipt{}, nil
}

func (e *recordingEngine) last(t *rapid.T) graph.Batch {
	if len(e.batches) == 0 {
		t.Fatal("no batch applied")
	}
	return e.batches[len(e.batches)-1]
}

// cacheStamps maps cache entry names to their modification time.
func cacheStamps(dir string) map[string]time.Time {
	out := map[string]time.Time{}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if info, err := e.Info(); err == nil && !e.IsDir() {
			out[e.Name()] = info.ModTime()
		}
	}
	return out
}

func appendedSymbol(lang Lang, n int) string {
	switch lang {
	case LangGo:
		return fmt.Sprintf("\nfunc added%d() {}\n", n)
	case LangPython:
		return fmt.Sprintf("\ndef added%d():\n    pass\n", n)
	}
	return fmt.Sprintf("\nfunction added%d() {}\n", n)
}

func TestIncrementalBuildEqualsFullBuildProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		repo := genRepoGen(genRepoOpts{Junk: true, MaxFiles: 4}).Draw(t, "repo")
		dir, err := os.MkdirTemp("", "codegraph-incr")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		data, err := os.MkdirTemp("", "codegraph-incr-data")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(data)
		if err := repo.Write(dir); err != nil {
			t.Fatal(err)
		}
		srcs := repo.Sources()
		ctx := context.Background()
		incr := &recordingEngine{}
		cacheDir := ""
		extra := 0

		check := func(label string) {
			before := map[string]time.Time{}
			if cacheDir != "" {
				before = cacheStamps(cacheDir)
			}
			got, err := Build(ctx, incr, BuildRequest{Root: dir, DataDir: data})
			if err != nil {
				t.Fatalf("%s: incremental build: %v", label, err)
			}
			full := &recordingEngine{}
			want, err := Build(ctx, full, BuildRequest{Root: dir})
			if err != nil {
				t.Fatalf("%s: full build: %v", label, err)
			}
			if !reflect.DeepEqual(incr.last(t), full.last(t)) {
				t.Fatalf("%s: incremental batch differs from full build", label)
			}
			got.Retired, want.Retired = 0, 0
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: report\n incremental %+v\n full        %+v", label, got, want)
			}
			cacheDir = NewCache(data, got.RepoID).Dir()
			// Entries that existed before the build are never rewritten:
			// unchanged content is not extracted again.
			after := cacheStamps(cacheDir)
			for name, ts := range before {
				if !after[name].Equal(ts) {
					t.Fatalf("%s: cache entry %s rewritten or removed", label, name)
				}
			}
		}

		check("initial")
		steps := rapid.IntRange(1, 6).Draw(t, "steps")
		for s := 0; s < steps; s++ {
			paths := make([]string, 0, len(srcs))
			for p := range srcs {
				paths = append(paths, p)
			}
			sort.Strings(paths)
			op := rapid.SampledFrom([]string{"modify", "touch", "delete", "add", "revert"}).Draw(t, "op")
			if len(paths) == 0 {
				op = "add"
			}
			var label string
			switch op {
			case "modify", "touch", "delete", "revert":
				p := rapid.SampledFrom(paths).Draw(t, "path")
				full := filepath.Join(dir, filepath.FromSlash(p))
				label = op + " " + p
				switch op {
				case "modify":
					extra++
					nc := append(append([]byte{}, srcs[p]...), []byte(appendedSymbol(DetectLang(p), extra))...)
					if !DetectLang(p).Supported() || len(srcs[p]) > 0 && srcs[p][0] == 0 {
						nc = append(append([]byte{}, srcs[p]...), '\n')
					}
					if err := os.WriteFile(full, nc, 0o644); err != nil {
						t.Fatal(err)
					}
					srcs[p] = nc
				case "touch":
					when := time.Now().Add(time.Duration(rapid.IntRange(1, 1000).Draw(t, "secs")) * time.Hour)
					if err := os.Chtimes(full, when, when); err != nil {
						t.Fatal(err)
					}
				case "delete":
					if err := os.Remove(full); err != nil {
						t.Fatal(err)
					}
					delete(srcs, p)
				case "revert":
					// Restore the content of the original generation, if any.
					orig, ok := repo.Sources()[p]
					if !ok {
						continue
					}
					if err := os.WriteFile(full, orig, 0o644); err != nil {
						t.Fatal(err)
					}
					srcs[p] = orig
				}
			case "add":
				extra++
				l := rapid.SampledFrom(genLangs).Draw(t, "lang")
				p := fmt.Sprintf("added/n%d%s", extra, genExt(l))
				content := []byte(appendedSymbol(l, extra))
				if l == LangGo {
					content = append([]byte("package added\n"), content...)
				}
				full := filepath.Join(dir, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, content, 0o644); err != nil {
					t.Fatal(err)
				}
				srcs[p] = content
				label = "add " + p
			}
			check(fmt.Sprintf("step %d (%s)", s, label))
		}
	})
}

// TestTouchedFileIsNotExtractedAgain is the fixed example: a changed mtime
// with identical content hits the cache; changed content adds one entry.
func TestTouchedFileIsNotExtractedAgain(t *testing.T) {
	root := writeRepo(t, map[string]string{
		"a.go": "package p\n\nfunc A() {}\n",
		"b.go": "package p\n\nfunc B() { A() }\n",
	})
	data := t.TempDir()
	eng := &recordingEngine{}
	rep, err := Build(context.Background(), eng, BuildRequest{Root: root, DataDir: data})
	if err != nil {
		t.Fatal(err)
	}
	dir := NewCache(data, rep.RepoID).Dir()
	first := cacheStamps(dir)
	if len(first) != 2 {
		t.Fatalf("cache entries = %d, want 2", len(first))
	}
	when := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(root, "a.go"), when, when); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), eng, BuildRequest{Root: root, DataDir: data}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, cacheStamps(dir)) {
		t.Fatal("touched file was extracted again")
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package p\n\nfunc A2() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), eng, BuildRequest{Root: root, DataDir: data}); err != nil {
		t.Fatal(err)
	}
	if got := cacheStamps(dir); len(got) != 3 {
		t.Fatalf("cache entries = %d, want 3 (only the changed file extracted)", len(got))
	}
}
