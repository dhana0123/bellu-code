package codelink

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

func TestLinkFindingsAndDependencies(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := mkWrite(p, body); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package p\n\nimport _ \"example.com/dep\"\n\nfunc Outer() {\n\tInner()\n}\n\nfunc Inner() {\n\t_ = 1\n}\n")
	write("go.mod", "module x\n\ngo 1.22\n\nrequire example.com/dep v1.0.0\n")

	eng, err := graph.Open(ctx, graph.Config{Enabled: true, Dir: filepath.Join(t.TempDir(), "g"), Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close(ctx) })
	rep, err := codegraph.Build(ctx, eng, codegraph.BuildRequest{Root: root, Packages: []string{"example.com/dep"}})
	if err != nil {
		t.Fatal(err)
	}

	db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store := findings.New(db)
	t.Cleanup(store.Close)

	if _, err := eng.Ingest().Apply(ctx, batch.Batch{Collector: "host", Entities: []batch.Entity{
		{Type: "host", Identity: map[string]string{"hostname": "h1"}}}}); err != nil {
		t.Fatal(err)
	}
	asset, _ := identity.Hash("host", map[string]string{"hostname": "h1"})
	f := findings.Finding{
		ID: "f1", RuleID: "r", Title: "t", Type: findings.TypeCodeVulnerability, Severity: findings.SevHigh,
		Category: schema.OvCode, Status: findings.StatusOpen, AssetID: string(asset), Source: "test",
		Evidence: []findings.EvidenceRef{{Kind: "file", Ref: "a.go", Line: 10}},
	}
	if _, err := store.Report(ctx, findings.ScanRef{JobID: "j"}, []findings.Finding{f}); err != nil {
		t.Fatal(err)
	}
	if err := findings.NewProjector(store, eng).Project(ctx); err != nil {
		t.Fatal(err)
	}

	real, _ := realRoot(root)
	if _, err := eng.Ingest().Apply(ctx, batch.Batch{Collector: "codesec", Entities: []batch.Entity{
		{Type: "dependency", Identity: map[string]string{"repo": real, "name": "example.com/dep", "range": "v1.0.0"},
			Attributes: map[string]any{"name": "example.com/dep"}}}}); err != nil {
		t.Fatal(err)
	}
	lr, err := Link(ctx, eng, store, Request{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if lr.Imports != 1 {
		t.Fatalf("imports = %d", lr.Imports)
	}
	if lr.RepoID != rep.RepoID || lr.Affects != 2 {
		t.Fatalf("report = %+v", lr)
	}
	fid, _ := identity.Hash("finding", map[string]string{"id": "f1"})
	edges, err := eng.Query().Neighbors(ctx, graph.EntityID(fid), graph.NeighborOpts{Direction: graph.DirOut, RelationType: "affects"})
	if err != nil {
		t.Fatal(err)
	}
	var kinds = map[string]int{}
	for _, e := range edges.Items {
		ent, err := eng.Query().Entity(ctx, e.To, nil)
		if err != nil {
			t.Fatal(err)
		}
		kinds[ent.Type]++
		if ent.Type == "code_symbol" && ent.Attributes["name"] != "Inner" {
			t.Fatalf("linked symbol %v, want Inner", ent.Attributes["name"])
		}
	}
	if kinds["code_file"] != 1 || kinds["code_symbol"] != 1 {
		t.Fatalf("affects targets = %v", kinds)
	}

	// Resolving the finding removes it from the graph; relinking retires its links.
	if _, err := store.ResolveMissing(ctx, findings.ScanRef{JobID: "j2"}, string(asset), "test", map[string]struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := findings.NewProjector(store, eng).Project(ctx); err != nil {
		t.Fatal(err)
	}
	lr, err = Link(ctx, eng, store, Request{Root: root})
	if err != nil || lr.Affects != 0 {
		t.Fatalf("relink = %+v, %v", lr, err)
	}
}

func TestInnermostPicksSmallestRangeThenID(t *testing.T) {
	syms := []symbolInfo{{"b", 1, 10}, {"c", 3, 5}, {"a", 3, 5}, {"d", 6, 9}}
	if got := innermost(syms, 4); got != "a" {
		t.Fatalf("got %q", got)
	}
	if got := innermost(syms, 20); got != "" {
		t.Fatalf("got %q", got)
	}
}

func mkWrite(p, body string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(body), 0o644)
}
