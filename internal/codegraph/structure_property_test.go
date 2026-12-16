package codegraph

// Property 33: Graph structure and confidence.
//
// **Validates: Requirements 14.5, 14.6, 14.16**

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema/codeschema"
	"pgregory.net/rapid"
)

// entityDesc names an entity of the batch by path and qualified name.
type entityDesc struct{ Kind, Path, Qualified string }

func TestPropertyGraphStructureAndConfidence(t *testing.T) {
	eng := openEngine(t)
	rapid.Check(t, func(rt *rapid.T) {
		r := genRepoGen(genRepoOpts{Junk: true}).Draw(rt, "repo")
		root, err := os.MkdirTemp("", "codegraph-structure")
		if err != nil {
			rt.Fatal(err)
		}
		defer os.RemoveAll(root)
		if err := r.Write(root); err != nil {
			rt.Fatal(err)
		}

		// The report: skipped files are listed, status is success with warnings.
		rep, err := Build(context.Background(), eng, BuildRequest{Root: root})
		if err != nil {
			rt.Fatalf("build failed: %v (%+v)", err, rep)
		}
		var gotSkipped []string
		for _, s := range rep.Skipped {
			gotSkipped = append(gotSkipped, s.Path)
		}
		sort.Strings(gotSkipped)
		wantSkipped := r.SkippedPaths()
		if strings.Join(gotSkipped, ",") != strings.Join(wantSkipped, ",") {
			rt.Fatalf("skipped = %v, want %v", gotSkipped, wantSkipped)
		}
		wantStatus := StatusSuccess
		if len(wantSkipped) > 0 {
			wantStatus = StatusSuccessWithWarnings
		}
		if rep.Status != wantStatus {
			rt.Fatalf("status = %q, want %q", rep.Status, wantStatus)
		}
		if rep.Ambiguous != r.ExpectedAmbiguous() {
			rt.Fatalf("ambiguous = %d, want %d", rep.Ambiguous, r.ExpectedAmbiguous())
		}

		// The batch, assembled the way Build does it.
		repoID, err := RepoID(root)
		if err != nil {
			rt.Fatal(err)
		}
		walked, _, err := Walk(context.Background(), root)
		if err != nil {
			rt.Fatal(err)
		}
		skip := map[string]bool{}
		for _, p := range wantSkipped {
			skip[p] = true
		}
		var built []builtFile
		var results []FileResult
		for _, f := range walked {
			if skip[f.Path] {
				continue
			}
			lang := DetectLang(f.Path)
			if !lang.Supported() {
				built = append(built, builtFile{File: f})
				continue
			}
			src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
			if err != nil {
				rt.Fatal(err)
			}
			res := Extract(lang, f.Path, src)
			built = append(built, builtFile{File: f, Lang: lang, Lines: countLines(src)})
			results = append(results, res)
		}
		b, err := assembleBatch(repoID, "rev", built, Resolve(repoID, results, nil))
		if err != nil {
			rt.Fatal(err)
		}

		desc := map[string]entityDesc{}
		var gotFiles []string
		var gotSyms []expSymbol
		for _, e := range b.Entities {
			hid, err := identity.Hash(e.Type, e.Identity)
			if err != nil {
				rt.Fatal(err)
			}
			switch e.Type {
			case codeschema.KindFile:
				p := e.Identity["path"]
				desc[string(hid)] = entityDesc{e.Type, p, ""}
				gotFiles = append(gotFiles, p)
			case codeschema.KindSymbol:
				q, _ := e.Attributes["qualified_name"].(string)
				p, _ := e.Attributes["path"].(string)
				k, _ := e.Attributes["symbol_kind"].(string)
				desc[string(hid)] = entityDesc{e.Type, p, q}
				parent := ""
				if i := strings.LastIndex(q, "."); i >= 0 {
					parent = q[:i]
				}
				gotSyms = append(gotSyms, expSymbol{p, k, q, parent})
			}
		}

		// One file entity per file, one symbol entity per definition.
		sort.Strings(gotFiles)
		var wantFiles []string
		for _, p := range r.AllPaths() {
			if !skip[p] {
				wantFiles = append(wantFiles, p)
			}
		}
		if strings.Join(gotFiles, ",") != strings.Join(wantFiles, ",") {
			rt.Fatalf("file entities = %v, want %v", gotFiles, wantFiles)
		}
		sortSyms := func(s []expSymbol) {
			sort.Slice(s, func(i, j int) bool {
				a, c := s[i], s[j]
				if a.Path != c.Path {
					return a.Path < c.Path
				}
				if a.Qualified != c.Qualified {
					return a.Qualified < c.Qualified
				}
				return a.Kind < c.Kind
			})
		}
		sortSyms(gotSyms)
		wantSyms := r.ExpectedSymbols()
		if len(gotSyms) != len(wantSyms) {
			rt.Fatalf("symbols = %v, want %v", gotSyms, wantSyms)
		}
		for i := range gotSyms {
			if gotSyms[i] != wantSyms[i] {
				rt.Fatalf("symbol %d = %+v, want %+v", i, gotSyms[i], wantSyms[i])
			}
		}

		// Relations and their confidence.
		var gotRels, gotContains []string
		for _, rel := range b.Relations {
			from, ok1 := desc[rel.From]
			to, ok2 := desc[rel.To]
			conf, _ := rel.Attributes["confidence"].(string)
			if rel.Type == codeschema.RelInCommunity {
				continue
			}
			if !ok1 || !ok2 {
				rt.Fatalf("%s relation has an endpoint that is not a file or symbol", rel.Type)
			}
			if conf != string(ConfExtracted) && conf != string(ConfInferred) {
				rt.Fatalf("%s relation confidence %q", rel.Type, conf)
			}
			if rel.Type == codeschema.RelContains {
				if conf != string(ConfExtracted) {
					rt.Fatalf("contains relation confidence %q", conf)
				}
				gotContains = append(gotContains, from.Path+":"+from.Qualified+">"+to.Path+":"+to.Qualified)
				continue
			}
			e := expRelation{rel.Type, from.Path, from.Qualified, to.Path, to.Qualified, Confidence(conf)}
			gotRels = append(gotRels, e.String())
			// Extracted maps to code_extracted, inferred to code_inferred.
			wantM := MethodCodeExtracted
			if conf == string(ConfInferred) {
				wantM = MethodCodeInferred
			}
			if Confidence(conf).Method() != wantM {
				rt.Fatalf("method for %q = %q", conf, Confidence(conf).Method())
			}
		}
		sort.Strings(gotRels)
		var wantRels []string
		for _, e := range r.ExpectedRelations() {
			wantRels = append(wantRels, e.String())
		}
		if strings.Join(gotRels, "\n") != strings.Join(wantRels, "\n") {
			rt.Fatalf("relations\n got:\n%s\nwant:\n%s", strings.Join(gotRels, "\n"), strings.Join(wantRels, "\n"))
		}

		// contains: file -> top-level symbol, class -> method.
		var wantContains []string
		for _, s := range wantSyms {
			if s.Parent == "" {
				wantContains = append(wantContains, s.Path+":>"+s.Path+":"+s.Qualified)
			} else {
				wantContains = append(wantContains, s.Path+":"+s.Parent+">"+s.Path+":"+s.Qualified)
			}
		}
		sort.Strings(gotContains)
		sort.Strings(wantContains)
		if strings.Join(gotContains, "\n") != strings.Join(wantContains, "\n") {
			rt.Fatalf("contains\n got:\n%s\nwant:\n%s", strings.Join(gotContains, "\n"), strings.Join(wantContains, "\n"))
		}
	})
}
