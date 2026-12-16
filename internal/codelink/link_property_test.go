package codelink

// Feature: bellu-code-clean-rebuild, Property 37: Findings and dependencies link to code

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

const genDeps = 4

// genClassModel is a Python class with methods; the class range holds the
// method ranges, which gives nested symbol ranges.
type genClassModel struct {
	Name    string
	Methods []int // padding lines of each method body (>= 1)
}

type genPyFile struct {
	Path    string
	Imports []int // indexes of imported dependencies
	Classes []genClassModel
	Tail    int // padding lines after the last class
}

type genFinding struct {
	File int // index into files; == len(files) means a path with no code file
	Line int
}

type genModel struct {
	Files    []genPyFile
	Declared []int // dependency indexes with a dependency entity
	Findings []genFinding
}

func depName(i int) string { return fmt.Sprintf("dep%d", i) }

func (f genPyFile) render() string {
	var b strings.Builder
	for _, d := range f.Imports {
		fmt.Fprintf(&b, "import %s\n", depName(d))
	}
	for _, c := range f.Classes {
		fmt.Fprintf(&b, "class %s:\n", c.Name)
		for mi, pad := range c.Methods {
			fmt.Fprintf(&b, "    def m%d(self):\n", mi)
			for k := 0; k < pad; k++ {
				b.WriteString("        x = 1\n")
			}
		}
		if len(c.Methods) == 0 {
			b.WriteString("    pass\n")
		}
	}
	for k := 0; k < f.Tail; k++ {
		b.WriteString("y = 2\n")
	}
	return b.String()
}

func genModelGen() *rapid.Generator[genModel] {
	return rapid.Custom(func(t *rapid.T) genModel {
		var m genModel
		n := rapid.IntRange(1, 3).Draw(t, "files")
		for i := 0; i < n; i++ {
			f := genPyFile{Path: fmt.Sprintf("pkg%d/mod%d.py", i, i)}
			f.Imports = rapid.SliceOfNDistinct(rapid.IntRange(0, genDeps-1), 0, genDeps, rapid.ID[int]).Draw(t, "imports")
			for c, k := 0, rapid.IntRange(0, 3).Draw(t, "classes"); c < k; c++ {
				cm := genClassModel{Name: fmt.Sprintf("C%dx%d", i, c)}
				for mm, mk := 0, rapid.IntRange(0, 3).Draw(t, "methods"); mm < mk; mm++ {
					cm.Methods = append(cm.Methods, rapid.IntRange(1, 4).Draw(t, "pad"))
				}
				f.Classes = append(f.Classes, cm)
			}
			f.Tail = rapid.IntRange(0, 3).Draw(t, "tail")
			m.Files = append(m.Files, f)
		}
		m.Declared = rapid.SliceOfNDistinct(rapid.IntRange(0, genDeps-1), 0, genDeps, rapid.ID[int]).Draw(t, "declared")
		for k, fk := 0, rapid.IntRange(0, 6).Draw(t, "findings"); k < fk; k++ {
			m.Findings = append(m.Findings, genFinding{
				File: rapid.IntRange(0, n).Draw(t, "ffile"),
				Line: rapid.IntRange(1, 25).Draw(t, "fline"),
			})
		}
		return m
	})
}

type entRec struct {
	id    string
	attrs map[string]any
}

func findAll(t *rapid.T, q graph.Query, kind string, attrs map[string]string) []entRec {
	var out []entRec
	cursor := ""
	for {
		page, err := q.Find(context.Background(), graph.FindQuery{Type: kind, Attributes: attrs,
			Paging: graph.Paging{PageSize: 500, Cursor: cursor}})
		if err != nil {
			t.Fatalf("find %s: %v", kind, err)
		}
		for _, e := range page.Items {
			out = append(out, entRec{string(e.ID), e.Attributes})
		}
		if page.NextCursor == "" {
			return out
		}
		cursor = page.NextCursor
	}
}

func intAttr(t *rapid.T, e entRec, k string) int {
	n, ok := toInt(e.attrs[k])
	if !ok {
		t.Fatalf("entity %s: attribute %s = %v", e.id, k, e.attrs[k])
	}
	return n
}

func outTargets(t *rapid.T, q graph.Query, from, rel string) []string {
	var out []string
	cursor := ""
	for {
		page, err := q.Neighbors(context.Background(), graph.EntityID(from), graph.NeighborOpts{
			Direction: graph.DirOut, RelationType: rel, Paging: graph.Paging{PageSize: 500, Cursor: cursor}})
		if err != nil {
			t.Fatalf("neighbors: %v", err)
		}
		for _, e := range page.Items {
			out = append(out, string(e.To))
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	sort.Strings(out)
	return out
}

func inSources(t *rapid.T, q graph.Query, to, rel string) []string {
	var out []string
	cursor := ""
	for {
		page, err := q.Neighbors(context.Background(), graph.EntityID(to), graph.NeighborOpts{
			Direction: graph.DirIn, RelationType: rel, Paging: graph.Paging{PageSize: 500, Cursor: cursor}})
		if err != nil {
			t.Fatalf("neighbors: %v", err)
		}
		for _, e := range page.Items {
			out = append(out, string(e.From))
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	sort.Strings(out)
	return out
}

// **Validates: Requirements 14.14, 14.15**
func TestPropertyFindingsAndDependenciesLinkToCode(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := genModelGen().Draw(t, "model")
		ctx := context.Background()

		root, err := os.MkdirTemp("", "codelink-prop")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		for _, f := range m.Files {
			if err := mkWrite(filepath.Join(root, filepath.FromSlash(f.Path)), f.render()); err != nil {
				t.Fatal(err)
			}
		}
		stateDir, err := os.MkdirTemp("", "codelink-state")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(stateDir)

		eng, err := graph.Open(ctx, graph.Config{Enabled: true, Dir: filepath.Join(stateDir, "g"), Logger: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		defer eng.Close(ctx)
		var pkgs []string
		for i := 0; i < genDeps; i++ {
			pkgs = append(pkgs, depName(i))
		}
		rep, err := codegraph.Build(ctx, eng, codegraph.BuildRequest{Root: root, Packages: pkgs})
		if err != nil {
			t.Fatal(err)
		}

		db, err := sqlite.Open(ctx, stateDir, "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		store := findings.New(db)
		defer store.Close()

		if _, err := eng.Ingest().Apply(ctx, batch.Batch{Collector: "host", Entities: []batch.Entity{
			{Type: "host", Identity: map[string]string{"hostname": "h1"}}}}); err != nil {
			t.Fatal(err)
		}
		asset, _ := identity.Hash("host", map[string]string{"hostname": "h1"})
		var fs []findings.Finding
		for i, g := range m.Findings {
			path := "missing/none.py"
			if g.File < len(m.Files) {
				path = m.Files[g.File].Path
			}
			fs = append(fs, findings.Finding{
				ID: fmt.Sprintf("f%d", i), RuleID: fmt.Sprintf("r%d", i), Title: "t",
				Type: findings.TypeCodeVulnerability, Severity: findings.SevHigh,
				Category: schema.OvCode, Status: findings.StatusOpen, AssetID: string(asset), Source: "test",
				Evidence: []findings.EvidenceRef{{Kind: "file", Ref: path, Line: g.Line}},
			})
		}
		if len(fs) > 0 {
			if _, err := store.Report(ctx, findings.ScanRef{JobID: "j"}, fs); err != nil {
				t.Fatal(err)
			}
		}
		if err := findings.NewProjector(store, eng).Project(ctx); err != nil {
			t.Fatal(err)
		}

		real, err := realRoot(root)
		if err != nil {
			t.Fatal(err)
		}
		declared := map[int]string{}
		for _, d := range m.Declared {
			res, err := eng.Ingest().Apply(ctx, batch.Batch{Collector: fmt.Sprintf("codesec/%d", d), Entities: []batch.Entity{
				{Type: "dependency", Identity: map[string]string{"repo": real, "name": depName(d), "range": "1.0.0"},
					Attributes: map[string]any{"name": depName(d)}}}})
			_ = res
			if err != nil {
				t.Fatal(err)
			}
			h, _ := identity.Hash("dependency", map[string]string{"repo": real, "name": depName(d), "range": "1.0.0"})
			declared[d] = string(h)
		}

		if _, err := Link(ctx, eng, store, Request{Root: root}); err != nil {
			t.Fatal(err)
		}
		q := eng.Query()

		// Read the graph's own view of files and symbols.
		repoAttr := map[string]string{"repo": rep.RepoID}
		fileID := map[string]string{}
		for _, e := range findAll(t, q, codeschema.KindFile, repoAttr) {
			fileID[e.attrs["path"].(string)] = e.id
		}
		type sym struct {
			id         string
			start, end int
		}
		symsByPath := map[string][]sym{}
		for _, e := range findAll(t, q, codeschema.KindSymbol, repoAttr) {
			p := e.attrs["path"].(string)
			symsByPath[p] = append(symsByPath[p], sym{e.id, intAttr(t, e, "start_line"), intAttr(t, e, "end_line")})
		}

		codeIDs := map[string]bool{}
		for _, id := range fileID {
			codeIDs[id] = true
		}
		for _, ss := range symsByPath {
			for _, s := range ss {
				codeIDs[s.id] = true
			}
		}

		// Findings: the file, plus the innermost symbol holding the line.
		for i, g := range m.Findings {
			fid, _ := identity.Hash("finding", map[string]string{"id": fmt.Sprintf("f%d", i)})
			// The projector also links a finding to its asset; keep code targets.
			var got []string
			for _, id := range outTargets(t, q, string(fid), codeschema.RelAffects) {
				if codeIDs[id] {
					got = append(got, id)
				}
			}
			var want []string
			if g.File < len(m.Files) {
				p := m.Files[g.File].Path
				id, ok := fileID[p]
				if !ok {
					t.Fatalf("file %s missing from the code graph", p)
				}
				want = append(want, id)
				best := ""
				bestSize := -1
				for _, s := range symsByPath[p] {
					if g.Line < s.start || g.Line > s.end {
						continue
					}
					size := s.end - s.start
					if bestSize < 0 || size < bestSize || (size == bestSize && s.id < best) {
						best, bestSize = s.id, size
					}
				}
				if best != "" {
					want = append(want, best)
				}
			}
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("finding f%d at %v: affects %v, want %v", i, g, got, want)
			}
		}

		// Dependencies: exactly the files whose imports name the package.
		for d := 0; d < genDeps; d++ {
			id, ok := declared[d]
			if !ok {
				continue
			}
			var want []string
			for _, f := range m.Files {
				for _, imp := range f.Imports {
					if imp == d {
						want = append(want, fileID[f.Path])
					}
				}
			}
			sort.Strings(want)
			got := inSources(t, q, id, codeschema.RelImports)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("dependency %s: imported by %v, want %v", depName(d), got, want)
			}
		}
	})
}
