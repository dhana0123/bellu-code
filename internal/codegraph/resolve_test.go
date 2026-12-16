package codegraph

import (
	"strings"
	"testing"
)

func extractAll(t *testing.T, src map[string]string) []FileResult {
	t.Helper()
	var out []FileResult
	for p, s := range src {
		l := DetectLang(p)
		res := Extract(l, p, []byte(s))
		if len(res.Errors) > 0 {
			t.Fatalf("%s: %v", p, res.Errors)
		}
		out = append(out, res)
	}
	return out
}

func findRel(res Resolution, typ, fromQ, toQ string) *Relation {
	name := map[string]string{}
	for _, s := range res.Symbols {
		name[s.BID] = s.Path + ":" + s.Symbol.Qualified
	}
	for i, r := range res.Relations {
		if r.Type == typ && strings.HasSuffix(name[r.From.BID], ":"+fromQ) && strings.HasSuffix(name[r.To.BID], ":"+toQ) {
			return &res.Relations[i]
		}
	}
	return nil
}

func TestResolveConfidence(t *testing.T) {
	files := extractAll(t, map[string]string{
		"a.go": "package p\n\nfunc Local() {}\n\nfunc Run() {\n\tLocal()\n\tUnique()\n\tDup()\n}\n",
		"b.go": "package p\n\nfunc Unique() {}\n\nfunc Dup() {}\n",
		"c.go": "package p\n\nfunc Dup() {}\n",
	})
	res := Resolve("r1", files, nil)
	if r := findRel(res, RelCalls, "Run", "Local"); r == nil || r.Confidence != ConfExtracted || r.Method != MethodCodeExtracted {
		t.Fatalf("same-file call: %+v", r)
	}
	if r := findRel(res, RelCalls, "Run", "Unique"); r == nil || r.Confidence != ConfInferred || r.Method != MethodCodeInferred {
		t.Fatalf("cross-file call: %+v", r)
	}
	if r := findRel(res, RelCalls, "Run", "Dup"); r != nil {
		t.Fatalf("ambiguous call linked: %+v", r)
	}
	if res.Ambiguous != 1 {
		t.Fatalf("ambiguous = %d, want 1", res.Ambiguous)
	}
}

func TestResolveImports(t *testing.T) {
	files := extractAll(t, map[string]string{
		"src/main.ts":  "import { helper } from './util';\nimport lodash from 'lodash';\n\nexport function main() {\n  helper();\n}\n",
		"src/util.ts":  "export function helper() {}\n",
		"src/other.ts": "export function helper() {}\n",
	})
	res := Resolve("r1", files, []string{"lodash"})
	r := findRel(res, RelCalls, "main", "helper")
	if r == nil || r.Confidence != ConfExtracted || !strings.Contains(r.To.Path, "util.ts") {
		t.Fatalf("imported call: %+v", r)
	}
	var file, pkg bool
	for _, rel := range res.Relations {
		if rel.Type != RelImports {
			continue
		}
		file = file || (rel.To.Kind == NodeFile && rel.To.Path == "src/util.ts" && rel.From.Path == "src/main.ts")
		pkg = pkg || (rel.To.Kind == NodePackage && rel.To.Package == "lodash")
	}
	if !file || !pkg {
		t.Fatalf("imports: file=%v pkg=%v rels=%+v", file, pkg, res.Relations)
	}
}

func TestResolveOrderIndependent(t *testing.T) {
	files := extractAll(t, map[string]string{
		"a.go": "package p\n\nfunc Run() { Unique() }\n",
		"b.go": "package p\n\nfunc Unique() {}\n",
	})
	rev := []FileResult{files[1], files[0]}
	a, b := Resolve("r", files, nil), Resolve("r", rev, nil)
	if len(a.Relations) != len(b.Relations) || len(a.Symbols) != len(b.Symbols) {
		t.Fatal("result depends on input order")
	}
	for i := range a.Relations {
		if a.Relations[i] != b.Relations[i] {
			t.Fatalf("relation %d differs", i)
		}
	}
}

func TestSymbolBID(t *testing.T) {
	a := SymbolBID("r1", "pkg/a.py", "function", "f")
	if !strings.HasPrefix(a, "bid:sym:") || len(a) != len("bid:sym:")+26 {
		t.Fatalf("form: %s", a)
	}
	if a != SymbolBID("r1", "pkg\\a.py", "function", "f") {
		t.Fatal("path separator changes id")
	}
	for _, o := range []string{
		SymbolBID("r2", "pkg/a.py", "function", "f"),
		SymbolBID("r1", "pkg/b.py", "function", "f"),
		SymbolBID("r1", "pkg/a.py", "method", "f"),
		SymbolBID("r1", "pkg/a.py", "function", "g"),
	} {
		if o == a {
			t.Fatal("distinct inputs share an id")
		}
	}
}
