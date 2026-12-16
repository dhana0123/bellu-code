package codegraph

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/graph"
)

func openEngine(t *testing.T) graph.Engine {
	t.Helper()
	e, err := graph.Open(context.Background(), graph.Config{
		Enabled: true, Dir: filepath.Join(t.TempDir(), "g"),
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close(context.Background()) })
	return e
}

func writeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, c := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

var sampleRepo = map[string]string{
	"a.go":      "package p\n\nfunc A() { B() }\n\nfunc B() {}\n",
	"b.go":      "package p\n\nfunc C() { A() }\n",
	"bad.go":    "package p\n\nfunc (((\n",
	"bin.py":    "x = 1\x00\n",
	"README.md": "# hi\n",
}

func TestBuildAppliesBatchAndReportsSkips(t *testing.T) {
	eng := openEngine(t)
	root := writeRepo(t, sampleRepo)
	var events []string
	rep, err := Build(context.Background(), eng, BuildRequest{
		Root: root, DataDir: t.TempDir(),
		Events: func(typ string, data json.RawMessage) { events = append(events, typ) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != StatusSuccessWithWarnings || len(rep.Skipped) != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.Skipped[0].Path != "bad.go" || rep.Skipped[1].Path != "bin.py" {
		t.Fatalf("skipped = %+v", rep.Skipped)
	}
	if rep.Entities == 0 || rep.Relations == 0 || rep.RepoID == "" || rep.Revision == "" {
		t.Fatalf("report = %+v", rep)
	}
	if len(events) != 1 || events[0] != EventBuild {
		t.Fatalf("events = %v", events)
	}
}

func TestBuildCacheDoesNotChangeBatchAndDeletedFilesRetire(t *testing.T) {
	eng := openEngine(t)
	root := writeRepo(t, sampleRepo)
	data := t.TempDir()
	first, err := Build(context.Background(), eng, BuildRequest{Root: root, DataDir: data})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Build(context.Background(), eng, BuildRequest{Root: root, DataDir: data})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || second.Retired != 0 {
		t.Fatalf("cached build differs: %+v vs %+v", first, second)
	}
	if err := os.Remove(filepath.Join(root, "b.go")); err != nil {
		t.Fatal(err)
	}
	third, err := Build(context.Background(), eng, BuildRequest{Root: root, DataDir: data})
	if err != nil {
		t.Fatal(err)
	}
	if third.Retired == 0 || third.Entities >= first.Entities {
		t.Fatalf("deleted file not retired: %+v", third)
	}
}

func TestBuildFailureAppliesNothing(t *testing.T) {
	eng := openEngine(t)
	root := writeRepo(t, sampleRepo)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var got BuildReport
	rep, err := Build(ctx, eng, BuildRequest{Root: root, Events: func(_ string, d json.RawMessage) { _ = json.Unmarshal(d, &got) }})
	if err == nil || rep.Status != StatusFailed || rep.Cause == "" || got.Status != StatusFailed {
		t.Fatalf("cancelled build: %+v, %v", rep, err)
	}
	rep, err = Build(context.Background(), eng, BuildRequest{Root: filepath.Join(root, "missing")})
	if err == nil || rep.Status != StatusFailed {
		t.Fatalf("missing root: %+v, %v", rep, err)
	}
}

func TestBatchIsSortedAndHasNoBuildTime(t *testing.T) {
	root := writeRepo(t, sampleRepo)
	repoID, _ := RepoID(root)
	walked, _, err := Walk(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	var built []builtFile
	var results []FileResult
	for _, f := range walked {
		if lang := DetectLang(f.Path); lang == LangGo && f.Path != "bad.go" {
			src, _ := os.ReadFile(filepath.Join(root, f.Path))
			built = append(built, builtFile{File: f, Lang: lang, Lines: countLines(src)})
			results = append(results, Extract(lang, f.Path, src))
		}
	}
	b, err := assembleBatch(repoID, "rev", built, Resolve(repoID, results, nil))
	if err != nil {
		t.Fatal(err)
	}
	if b.Collector != "code/"+repoID || !b.ObservedAt.IsZero() {
		t.Fatalf("collector %q observed %v", b.Collector, b.ObservedAt)
	}
	for i := 1; i < len(b.Relations); i++ {
		p, c := b.Relations[i-1], b.Relations[i]
		if p.Type > c.Type || (p.Type == c.Type && p.From > c.From) {
			t.Fatalf("relations not sorted at %d", i)
		}
	}
}
