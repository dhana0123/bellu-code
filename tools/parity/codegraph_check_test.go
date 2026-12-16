package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	apigraph "github.com/dhana0123/bellu-code/internal/api/graph"
	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/codelink"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

const fixtureDir = "../../testdata/fixtures"

type cgExpected struct {
	Files []struct {
		Path string `json:"path"`
	} `json:"files"`
	Symbols []struct {
		Path      string `json:"path"`
		Qualified string `json:"qualified"`
		Kind      string `json:"kind"`
		StartLine int    `json:"start_line"`
	} `json:"symbols"`
	Communities [][]string `json:"communities"`
	Relations   []struct {
		Kind       string `json:"kind"`
		From       string `json:"from"`
		To         string `json:"to"`
		Confidence string `json:"confidence"`
	} `json:"relations"`
	FindingLinks []struct {
		Finding string `json:"finding"`
		File    string `json:"file"`
		Symbol  string `json:"symbol"`
	} `json:"finding_links"`
}

type wireEnt struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Label      string         `json:"label"`
	Attributes map[string]any `json:"attributes"`
}

type wireEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Type   string `json:"type"`
	Method string `json:"method"`
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtureDir, path))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func apiGet(t *testing.T, h http.Handler, url string, v any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
	if rec.Code != 200 {
		t.Fatalf("GET %s = %d %s", url, rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatal(err)
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	ents, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestParityCodeGraph builds the fixture repository into Bellu_Graph and
// compares files, symbols, communities, relations and the fixture finding's
// links with codegraph/expected.json, reading entities and edges through the
// graph route payloads.
func TestParityCodeGraph(t *testing.T) {
	ctx := context.Background()
	var exp cgExpected
	readJSON(t, "codegraph/expected.json", &exp)

	root := t.TempDir()
	copyTree(t, filepath.Join(fixtureDir, "codegraph/repo"), root)

	eng, err := graph.Open(ctx, graph.Config{Enabled: true, Dir: filepath.Join(t.TempDir(), "g"), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close(ctx) })
	rep, err := codegraph.Build(ctx, eng, codegraph.BuildRequest{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != codegraph.StatusSuccess {
		t.Fatalf("build report = %+v", rep)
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
	var fj struct {
		ID, RuleID, Title, Description, Type, Severity, Status string
		Evidence                                               []struct {
			Kind, Ref, Excerpt string
			Line               int
		}
	}
	readJSON(t, "codegraph/finding.json", &fj)
	f := findings.Finding{
		ID: fj.ID, RuleID: fj.RuleID, Title: fj.Title, Description: fj.Description,
		Type: findings.Type(fj.Type), Severity: findings.Severity(fj.Severity), Category: schema.OvCode,
		Status: findings.Status(fj.Status), AssetID: string(asset), Source: "parity",
	}
	for _, e := range fj.Evidence {
		f.Evidence = append(f.Evidence, findings.EvidenceRef{Kind: e.Kind, Ref: e.Ref, Line: e.Line, Excerpt: e.Excerpt})
	}
	if _, err := store.Report(ctx, findings.ScanRef{JobID: "parity"}, []findings.Finding{f}); err != nil {
		t.Fatal(err)
	}
	if err := findings.NewProjector(store, eng).Project(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := codelink.Link(ctx, eng, store, codelink.Request{Root: root}); err != nil {
		t.Fatal(err)
	}

	h := apigraph.New(eng, nil)
	list := func(typ string) []wireEnt {
		var pg struct {
			Items     []wireEnt `json:"items"`
			Truncated bool      `json:"truncated"`
		}
		apiGet(t, h, apigraph.Prefix+"/entities?type="+typ+"&limit=500", &pg)
		if pg.Truncated {
			t.Fatalf("%s list truncated", typ)
		}
		return pg.Items
	}

	// Name every file and symbol as the fixture does.
	name := map[string]string{} // entity id -> path or path::qualified
	sets := map[string][]string{}
	for _, e := range list("code_file") {
		p := attrStr(e, "path")
		name[e.ID] = p
		sets["files"] = append(sets["files"], p)
	}
	type sym struct {
		Path, Qualified, Kind string
		Line                  int
	}
	var gotSyms, wantSyms []sym
	for _, e := range list("code_symbol") {
		s := sym{attrStr(e, "path"), attrStr(e, "qualified_name"), attrStr(e, "symbol_kind"), attrInt(e, "start_line")}
		name[e.ID] = s.Path + "::" + s.Qualified
		gotSyms = append(gotSyms, s)
	}
	for _, s := range exp.Symbols {
		wantSyms = append(wantSyms, sym{s.Path, s.Qualified, s.Kind, s.StartLine})
	}
	less := func(a []sym) func(i, j int) bool {
		return func(i, j int) bool { return a[i].Path+"::"+a[i].Qualified < a[j].Path+"::"+a[j].Qualified }
	}
	sort.Slice(gotSyms, less(gotSyms))
	sort.Slice(wantSyms, less(wantSyms))
	if !reflect.DeepEqual(gotSyms, wantSyms) {
		t.Errorf("symbols\n got %+v\nwant %+v", gotSyms, wantSyms)
	}
	var wantFiles []string
	for _, f := range exp.Files {
		wantFiles = append(wantFiles, f.Path)
	}
	sort.Strings(wantFiles)
	sort.Strings(sets["files"])
	if !reflect.DeepEqual(sets["files"], wantFiles) {
		t.Errorf("files = %v, want %v", sets["files"], wantFiles)
	}

	// Relations and communities from the neighbors route.
	type rel struct{ Kind, From, To, Conf string }
	gotRels, wantRels := map[rel]bool{}, map[rel]bool{}
	commOf := map[string]string{}
	for id, n := range name {
		var pg struct {
			Items []wireEdge `json:"items"`
		}
		apiGet(t, h, apigraph.Prefix+"/entities/"+id+"/neighbors?direction=out&limit=500", &pg)
		for _, e := range pg.Items {
			switch e.Type {
			case "in_community":
				commOf[n] = e.To
			case "calls", "contains", "imports":
				to, ok := name[e.To]
				if !ok {
					t.Errorf("%s %s -> unknown entity %s", e.Type, n, e.To)
					continue
				}
				conf := strings.TrimPrefix(e.Method, "code_")
				gotRels[rel{e.Type, n, to, conf}] = true
			}
		}
	}
	for _, r := range exp.Relations {
		wantRels[rel{r.Kind, r.From, r.To, r.Confidence}] = true
	}
	for r := range wantRels {
		if !gotRels[r] {
			t.Errorf("missing relation %+v", r)
		}
	}
	for r := range gotRels {
		if !wantRels[r] {
			t.Errorf("unexpected relation %+v", r)
		}
	}

	// Communities: every symbol is in one; compare as a partition of symbols,
	// since the reference's Leiden labels and file members are not part of the model.
	groups := map[string][]string{}
	for n, c := range commOf {
		if strings.Contains(n, "::") {
			groups[c] = append(groups[c], n)
		}
	}
	var gotComms [][]string
	for _, g := range groups {
		sort.Strings(g)
		gotComms = append(gotComms, g)
	}
	sort.Slice(gotComms, func(i, j int) bool { return gotComms[i][0] < gotComms[j][0] })
	wantComms := append([][]string(nil), exp.Communities...)
	for _, g := range wantComms {
		sort.Strings(g)
	}
	sort.Slice(wantComms, func(i, j int) bool { return wantComms[i][0] < wantComms[j][0] })
	if !reflect.DeepEqual(gotComms, wantComms) {
		// Leiden splits are not unique (the reference split is one of several
		// valid ones), so fall back to partition validity: the same symbols are
		// covered exactly once and every community is connected by relations.
		checkPartition(t, gotComms, wantComms, func(a, b string) bool {
			for r := range wantRels {
				if (r.From == a && r.To == b) || (r.From == b && r.To == a) {
					return true
				}
			}
			return false
		})
	}

	// Finding links.
	for _, fl := range exp.FindingLinks {
		fid, _ := identity.Hash("finding", map[string]string{"id": fl.Finding})
		var pg struct {
			Items []wireEdge `json:"items"`
		}
		apiGet(t, h, apigraph.Prefix+"/entities/"+string(fid)+"/neighbors?direction=out&type=affects&limit=500", &pg)
		got := map[string]bool{}
		for _, e := range pg.Items {
			if n, ok := name[e.To]; ok { // the finding also affects its asset
				got[n] = true
			}
		}
		want := map[string]bool{fl.File: true, fl.Symbol: true}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("finding %s affects %v, want %v", fl.Finding, got, want)
		}
	}
}

func attrStr(e wireEnt, k string) string {
	s, _ := e.Attributes[k].(string)
	return s
}

func attrInt(e wireEnt, k string) int {
	f, _ := e.Attributes[k].(float64)
	return int(f)
}

func checkPartition(t *testing.T, got, want [][]string, linked func(a, b string) bool) {
	t.Helper()
	count := func(c [][]string) map[string]int {
		m := map[string]int{}
		for _, g := range c {
			for _, n := range g {
				m[n]++
			}
		}
		return m
	}
	gc, wc := count(got), count(want)
	for n, k := range gc {
		if k != 1 || wc[n] != 1 {
			t.Errorf("communities: %s appears %d times (expected %d)", n, k, wc[n])
		}
	}
	for n := range wc {
		if gc[n] == 0 {
			t.Errorf("communities: %s is in no community", n)
		}
	}
	for _, g := range got {
		seen := map[string]bool{g[0]: true}
		queue := []string{g[0]}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, n := range g {
				if !seen[n] && linked(cur, n) {
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
		if len(seen) != len(g) {
			t.Errorf("community %v is not connected", g)
		}
	}
}
