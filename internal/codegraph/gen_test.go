package codegraph

// Source repository generator for the code-graph property tests.
//
// genRepo draws a small repository model (files, functions, classes with
// methods, interfaces, imports, calls and heritage) and renders it as Go,
// Python and TypeScript sources. The model knows which symbols and relations
// the extractor and resolver must find and with which confidence, so a
// property test can compare a build against the expectation without
// re-implementing resolution. Every name is unique per repository except the
// deliberately duplicated "dup" functions, which model ambiguous references.
// Optionally the repository also holds files with syntax errors and binary
// files (Requirement 14.16).

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// callVia says how a generated reference is meant to resolve.
type callVia int

const (
	// viaSame targets a function of the same file: confidence extracted.
	viaSame callVia = iota
	// viaImport targets a function of an explicitly imported file of the
	// same language: confidence extracted.
	viaImport
	// viaUnique targets a name defined exactly once in another file and not
	// imported: confidence inferred.
	viaUnique
	// viaAmbiguous targets a name defined in two other files: no relation.
	viaAmbiguous
)

type genCall struct {
	Via        callVia
	TargetFile int    // index into genRepo.Files
	Target     string // function name
}

type genFunc struct {
	Name  string
	Calls []genCall
}

type genClass struct {
	Name    string
	Methods []genFunc
	// Extends names a class; ExtendsFile is its file index.
	Extends     string
	ExtendsFile int
	ExtendsVia  callVia
	// Implements names an interface of the same file (TypeScript only).
	Implements string
}

// genFile is one valid source file of the model.
type genFile struct {
	Path    string
	Lang    Lang
	Pkg     string // Go package and import-path segment
	Funcs   []genFunc
	Classes []genClass
	Ifaces  []string
}

// genJunk is a file the build must skip: a syntax error or binary content.
type genJunk struct {
	Path    string
	Content []byte
	// Skipped reports whether Build lists the file as skipped. A binary file
	// with an unsupported extension is simply a file without symbols.
	Skipped bool
	Binary  bool
}

// genRepo is the model of one generated repository.
type genRepo struct {
	Files []genFile
	Junk  []genJunk
}

// expSymbol is an expected code_symbol.
type expSymbol struct {
	Path, Kind, Qualified, Parent string
}

// expRelation is an expected relation. For imports From/To are file paths
// and the qualified names are empty.
type expRelation struct {
	Type            string
	FromPath, FromQ string
	ToPath, ToQ     string
	Confidence      Confidence
}

func (e expRelation) String() string {
	return fmt.Sprintf("%s|%s:%s|%s:%s|%s", e.Type, e.FromPath, e.FromQ, e.ToPath, e.ToQ, e.Confidence)
}

var genLangs = []Lang{LangGo, LangPython, LangTypeScript}

func genExt(l Lang) string {
	switch l {
	case LangGo:
		return ".go"
	case LangPython:
		return ".py"
	}
	return ".ts"
}

// ---------------------------------------------------------------------
// Expectations

// ExpectedSymbols lists every symbol the valid files define, sorted.
func (r *genRepo) ExpectedSymbols() []expSymbol {
	var out []expSymbol
	for _, f := range r.Files {
		for _, fn := range f.Funcs {
			out = append(out, expSymbol{f.Path, KindFunction, fn.Name, ""})
		}
		for _, c := range f.Classes {
			out = append(out, expSymbol{f.Path, KindClass, c.Name, ""})
			for _, m := range c.Methods {
				out = append(out, expSymbol{f.Path, KindMethod, c.Name + "." + m.Name, c.Name})
			}
		}
		for _, i := range f.Ifaces {
			out = append(out, expSymbol{f.Path, KindInterface, i, ""})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Qualified != b.Qualified {
			return a.Qualified < b.Qualified
		}
		return a.Kind < b.Kind
	})
	return out
}

// ExpectedRelations lists the relations Resolve must produce, sorted by
// their string form. Ambiguous references are absent.
func (r *genRepo) ExpectedRelations() []expRelation {
	set := map[string]expRelation{}
	add := func(e expRelation) { set[e.String()] = e }
	conf := func(v callVia) Confidence {
		if v == viaUnique {
			return ConfInferred
		}
		return ConfExtracted
	}
	for i, f := range r.Files {
		call := func(from string, c genCall) {
			if c.Via == viaAmbiguous {
				return
			}
			t := r.Files[c.TargetFile]
			add(expRelation{RelCalls, f.Path, from, t.Path, c.Target, conf(c.Via)})
			if c.Via == viaImport {
				add(expRelation{RelImports, f.Path, "", t.Path, "", ConfExtracted})
			}
		}
		for _, fn := range f.Funcs {
			for _, c := range fn.Calls {
				call(fn.Name, c)
			}
		}
		for _, c := range f.Classes {
			for _, m := range c.Methods {
				for _, k := range m.Calls {
					call(c.Name+"."+m.Name, k)
				}
			}
			if c.Extends != "" {
				add(expRelation{RelInherits, f.Path, c.Name, r.Files[c.ExtendsFile].Path, c.Extends, conf(c.ExtendsVia)})
			}
			if c.Implements != "" {
				add(expRelation{RelImplements, f.Path, c.Name, f.Path, c.Implements, ConfExtracted})
			}
		}
		_ = i
	}
	out := make([]expRelation, 0, len(set))
	for _, e := range set {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// ExpectedAmbiguous is the number of references Resolve must count as
// ambiguous.
func (r *genRepo) ExpectedAmbiguous() int {
	n := 0
	count := func(fn genFunc) {
		for _, c := range fn.Calls {
			if c.Via == viaAmbiguous {
				n++
			}
		}
	}
	for _, f := range r.Files {
		for _, fn := range f.Funcs {
			count(fn)
		}
		for _, c := range f.Classes {
			for _, m := range c.Methods {
				count(m)
			}
		}
	}
	return n
}

// ValidPaths lists the paths of the model files, sorted.
func (r *genRepo) ValidPaths() []string {
	var out []string
	for _, f := range r.Files {
		out = append(out, f.Path)
	}
	sort.Strings(out)
	return out
}

// SkippedPaths lists the junk files Build must report as skipped, sorted.
func (r *genRepo) SkippedPaths() []string {
	var out []string
	for _, j := range r.Junk {
		if j.Skipped {
			out = append(out, j.Path)
		}
	}
	sort.Strings(out)
	return out
}

// AllPaths lists every file of the repository, sorted.
func (r *genRepo) AllPaths() []string {
	out := r.ValidPaths()
	for _, j := range r.Junk {
		out = append(out, j.Path)
	}
	sort.Strings(out)
	return out
}

// Sources returns the content of every file by path.
func (r *genRepo) Sources() map[string][]byte {
	m := map[string][]byte{}
	for i := range r.Files {
		m[r.Files[i].Path] = []byte(r.render(i))
	}
	for _, j := range r.Junk {
		m[j.Path] = j.Content
	}
	return m
}

// Write creates the repository under dir.
func (r *genRepo) Write(dir string) error {
	for p, src := range r.Sources() {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, src, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Rendering

func (r *genRepo) render(i int) string {
	f := r.Files[i]
	var b strings.Builder
	switch f.Lang {
	case LangGo:
		r.renderGo(&b, f)
	case LangPython:
		r.renderPython(&b, f)
	default:
		r.renderTS(&b, f)
	}
	return b.String()
}

// callLines renders the call statements of fn, one per line.
func (r *genRepo) callExprs(f genFile, fn genFunc) []string {
	var out []string
	for _, c := range fn.Calls {
		t := r.Files[c.TargetFile]
		if f.Lang == LangGo && c.Via == viaImport {
			out = append(out, t.Pkg+"."+c.Target+"()")
		} else {
			out = append(out, c.Target+"()")
		}
	}
	return out
}

// importedNames returns, per target file index, the sorted function names
// the file imports.
func (r *genRepo) importedNames(f genFile) map[int][]string {
	m := map[int][]string{}
	seen := map[string]bool{}
	visit := func(fn genFunc) {
		for _, c := range fn.Calls {
			k := fmt.Sprint(c.TargetFile, c.Target)
			if c.Via == viaImport && !seen[k] {
				seen[k] = true
				m[c.TargetFile] = append(m[c.TargetFile], c.Target)
			}
		}
	}
	for _, fn := range f.Funcs {
		visit(fn)
	}
	for _, c := range f.Classes {
		for _, mm := range c.Methods {
			visit(mm)
		}
	}
	for k := range m {
		sort.Strings(m[k])
	}
	return m
}

func sortedFileIdx(m map[int][]string) []int {
	var ks []int
	for k := range m {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	return ks
}

func (r *genRepo) renderGo(b *strings.Builder, f genFile) {
	fmt.Fprintf(b, "package %s\n\n", f.Pkg)
	imp := r.importedNames(f)
	if len(imp) > 0 {
		b.WriteString("import (\n")
		for _, k := range sortedFileIdx(imp) {
			fmt.Fprintf(b, "\t\"example.com/gen/%s\"\n", r.Files[k].Pkg)
		}
		b.WriteString(")\n\n")
	}
	for _, i := range f.Ifaces {
		fmt.Fprintf(b, "type %s interface {\n}\n\n", i)
	}
	for _, c := range f.Classes {
		fmt.Fprintf(b, "type %s struct {\n", c.Name)
		if c.Extends != "" {
			fmt.Fprintf(b, "\t%s\n", c.Extends)
		}
		b.WriteString("\tn int\n}\n\n")
		for _, m := range c.Methods {
			fmt.Fprintf(b, "func (r *%s) %s() {\n", c.Name, m.Name)
			for _, e := range r.callExprs(f, m) {
				fmt.Fprintf(b, "\t%s\n", e)
			}
			b.WriteString("}\n\n")
		}
	}
	for _, fn := range f.Funcs {
		fmt.Fprintf(b, "func %s() {\n", fn.Name)
		for _, e := range r.callExprs(f, fn) {
			fmt.Fprintf(b, "\t%s\n", e)
		}
		b.WriteString("}\n\n")
	}
}

func (r *genRepo) renderPython(b *strings.Builder, f genFile) {
	imp := r.importedNames(f)
	for _, k := range sortedFileIdx(imp) {
		mod := strings.TrimSuffix(r.Files[k].Path, ".py")
		for _, n := range imp[k] {
			fmt.Fprintf(b, "from %s import %s\n", mod, n)
		}
	}
	if len(imp) > 0 {
		b.WriteString("\n")
	}
	body := func(indent string, exprs []string) {
		if len(exprs) == 0 {
			fmt.Fprintf(b, "%spass\n", indent)
		}
		for _, e := range exprs {
			fmt.Fprintf(b, "%s%s\n", indent, e)
		}
	}
	for _, c := range f.Classes {
		if c.Extends != "" {
			fmt.Fprintf(b, "class %s(%s):\n", c.Name, c.Extends)
		} else {
			fmt.Fprintf(b, "class %s:\n", c.Name)
		}
		if len(c.Methods) == 0 {
			b.WriteString("    pass\n")
		}
		for _, m := range c.Methods {
			fmt.Fprintf(b, "    def %s(self):\n", m.Name)
			body("        ", r.callExprs(f, m))
		}
		b.WriteString("\n")
	}
	for _, fn := range f.Funcs {
		fmt.Fprintf(b, "def %s():\n", fn.Name)
		body("    ", r.callExprs(f, fn))
		b.WriteString("\n")
	}
}

func (r *genRepo) renderTS(b *strings.Builder, f genFile) {
	imp := r.importedNames(f)
	for _, k := range sortedFileIdx(imp) {
		mod := "./" + strings.TrimSuffix(filepath.Base(r.Files[k].Path), ".ts")
		fmt.Fprintf(b, "import { %s } from %q;\n", strings.Join(imp[k], ", "), mod)
	}
	if len(imp) > 0 {
		b.WriteString("\n")
	}
	for _, i := range f.Ifaces {
		fmt.Fprintf(b, "interface %s {\n}\n\n", i)
	}
	for _, c := range f.Classes {
		fmt.Fprintf(b, "class %s", c.Name)
		if c.Extends != "" {
			fmt.Fprintf(b, " extends %s", c.Extends)
		}
		if c.Implements != "" {
			fmt.Fprintf(b, " implements %s", c.Implements)
		}
		b.WriteString(" {\n")
		for _, m := range c.Methods {
			fmt.Fprintf(b, "  %s() {\n", m.Name)
			for _, e := range r.callExprs(f, m) {
				fmt.Fprintf(b, "    %s;\n", e)
			}
			b.WriteString("  }\n")
		}
		b.WriteString("}\n\n")
	}
	for _, fn := range f.Funcs {
		fmt.Fprintf(b, "function %s() {\n", fn.Name)
		for _, e := range r.callExprs(f, fn) {
			fmt.Fprintf(b, "  %s;\n", e)
		}
		b.WriteString("}\n\n")
	}
}

// ---------------------------------------------------------------------
// Generator

// genRepoOpts tunes genRepo.
type genRepoOpts struct {
	MaxFiles int  // valid files, at least 1 (default 5)
	Junk     bool // add syntax-error and binary files
}

// genRepoGen draws a repository model.
func genRepoGen(o genRepoOpts) *rapid.Generator[*genRepo] {
	if o.MaxFiles < 1 {
		o.MaxFiles = 5
	}
	return rapid.Custom(func(t *rapid.T) *genRepo {
		n := rapid.IntRange(1, o.MaxFiles).Draw(t, "files")
		r := &genRepo{}
		for i := 0; i < n; i++ {
			lang := rapid.SampledFrom(genLangs).Draw(t, "lang")
			f := genFile{Lang: lang, Pkg: fmt.Sprintf("pkg%d", i)}
			switch lang {
			case LangGo:
				f.Path = fmt.Sprintf("%s/main.go", f.Pkg)
			default:
				f.Path = fmt.Sprintf("mod%d%s", i, genExt(lang))
			}
			for j, k := 0, rapid.IntRange(1, 3).Draw(t, "funcs"); j < k; j++ {
				f.Funcs = append(f.Funcs, genFunc{Name: fmt.Sprintf("f%dx%d", i, j)})
			}
			for j, k := 0, rapid.IntRange(0, 2).Draw(t, "classes"); j < k; j++ {
				c := genClass{Name: fmt.Sprintf("C%dx%d", i, j)}
				for m, mk := 0, rapid.IntRange(0, 2).Draw(t, "methods"); m < mk; m++ {
					c.Methods = append(c.Methods, genFunc{Name: fmt.Sprintf("m%d", m)})
				}
				f.Classes = append(f.Classes, c)
			}
			if lang != LangPython && rapid.Bool().Draw(t, "iface") {
				f.Ifaces = append(f.Ifaces, fmt.Sprintf("I%d", i))
			}
			r.Files = append(r.Files, f)
		}
		genDups(t, r)
		genCalls(t, r)
		genHeritage(t, r)
		if o.Junk {
			genJunkFiles(t, r)
		}
		return r
	})
}

// genDups adds functions defined in two files, the targets of ambiguous
// calls. They only exist when a third file can call them.
func genDups(t *rapid.T, r *genRepo) {
	if len(r.Files) < 3 {
		return
	}
	for d, k := 0, rapid.IntRange(0, 2).Draw(t, "dups"); d < k; d++ {
		a := rapid.IntRange(0, len(r.Files)-1).Draw(t, "dupA")
		b := rapid.IntRange(0, len(r.Files)-1).Filter(func(x int) bool { return x != a }).Draw(t, "dupB")
		name := fmt.Sprintf("dup%d", d)
		r.Files[a].Funcs = append(r.Files[a].Funcs, genFunc{Name: name})
		r.Files[b].Funcs = append(r.Files[b].Funcs, genFunc{Name: name})
	}
}

func isDup(name string) bool { return strings.HasPrefix(name, "dup") }

// genCalls fills the Calls of every function and method.
func genCalls(t *rapid.T, r *genRepo) {
	dups := map[string][]int{} // dup name -> holder files
	for i, f := range r.Files {
		for _, fn := range f.Funcs {
			if isDup(fn.Name) {
				dups[fn.Name] = append(dups[fn.Name], i)
			}
		}
	}
	var dupNames []string
	for n := range dups {
		dupNames = append(dupNames, n)
	}
	sort.Strings(dupNames)

	// route records, per file, the route chosen for each target name. An
	// import binds a name for the whole file, so one name cannot be reached
	// through two routes in the same file.
	route := map[int]map[string]callVia{}
	fill := func(i int, caller *genFunc) {
		if route[i] == nil {
			route[i] = map[string]callVia{}
		}
		f := r.Files[i]
		type cand struct {
			via callVia
			c   genCall
		}
		var cands []cand
		for fi, other := range r.Files {
			for _, fn := range other.Funcs {
				if isDup(fn.Name) {
					continue
				}
				switch {
				case fi == i:
					if fn.Name != caller.Name {
						cands = append(cands, cand{viaSame, genCall{viaSame, fi, fn.Name}})
					}
				case other.Lang == f.Lang:
					cands = append(cands, cand{viaImport, genCall{viaImport, fi, fn.Name}})
					cands = append(cands, cand{viaUnique, genCall{viaUnique, fi, fn.Name}})
				default:
					cands = append(cands, cand{viaUnique, genCall{viaUnique, fi, fn.Name}})
				}
			}
		}
		for _, n := range dupNames {
			held := false
			for _, h := range dups[n] {
				held = held || h == i
			}
			if !held {
				cands = append(cands, cand{viaAmbiguous, genCall{viaAmbiguous, dups[n][0], n}})
			}
		}
		if len(cands) == 0 {
			return
		}
		seen := map[string]bool{}
		for k, want := 0, rapid.IntRange(0, 3).Draw(t, "calls"); k < want; k++ {
			c := rapid.SampledFrom(cands).Draw(t, "call").c
			// A name is called once per caller.
			if seen[c.Target] {
				continue
			}
			if v, ok := route[i][c.Target]; ok && v != c.Via {
				continue
			}
			seen[c.Target], route[i][c.Target] = true, c.Via
			caller.Calls = append(caller.Calls, c)
		}
	}
	for i := range r.Files {
		f := &r.Files[i]
		for j := range f.Funcs {
			if !isDup(f.Funcs[j].Name) {
				fill(i, &f.Funcs[j])
			}
		}
		for j := range f.Classes {
			for m := range f.Classes[j].Methods {
				fill(i, &f.Classes[j].Methods[m])
			}
		}
	}
}

// genHeritage draws extends and implements edges. A class extends an earlier
// class of its own file (extracted) or a class of another file (inferred).
func genHeritage(t *rapid.T, r *genRepo) {
	for i := range r.Files {
		f := &r.Files[i]
		for j := range f.Classes {
			c := &f.Classes[j]
			type target struct {
				file int
				name string
				via  callVia
			}
			var ts []target
			for k := 0; k < j; k++ {
				ts = append(ts, target{i, f.Classes[k].Name, viaSame})
			}
			for fi, o := range r.Files {
				if fi == i {
					continue
				}
				for _, oc := range o.Classes {
					ts = append(ts, target{fi, oc.Name, viaUnique})
				}
			}
			if len(ts) > 0 && rapid.Bool().Draw(t, "extends") {
				x := rapid.SampledFrom(ts).Draw(t, "base")
				c.Extends, c.ExtendsFile, c.ExtendsVia = x.name, x.file, x.via
			}
			if f.Lang == LangTypeScript && len(f.Ifaces) > 0 && rapid.Bool().Draw(t, "implements") {
				c.Implements = f.Ifaces[0]
			}
		}
	}
}

// genJunkFiles adds files with syntax errors and binary content.
func genJunkFiles(t *rapid.T, r *genRepo) {
	broken := map[Lang]string{
		LangGo:         "package p\n\nfunc ((( {{\n",
		LangPython:     "def (:\n    class\n  )))\n",
		LangTypeScript: "function ( { class } ) ((\n",
	}
	for j, k := 0, rapid.IntRange(0, 2).Draw(t, "broken"); j < k; j++ {
		l := rapid.SampledFrom(genLangs).Draw(t, "brokenLang")
		r.Junk = append(r.Junk, genJunk{
			Path: fmt.Sprintf("junk/broken%d%s", j, genExt(l)), Content: []byte(broken[l]), Skipped: true,
		})
	}
	exts := []string{".go", ".py", ".ts", ".bin"}
	for j, k := 0, rapid.IntRange(0, 2).Draw(t, "binary"); j < k; j++ {
		ext := rapid.SampledFrom(exts).Draw(t, "binExt")
		body := rapid.SliceOfN(rapid.Byte(), 0, 32).Draw(t, "binBody")
		content := append([]byte{0x00, 0xff, 0xfe}, body...)
		r.Junk = append(r.Junk, genJunk{
			Path: fmt.Sprintf("junk/blob%d%s", j, ext), Content: content,
			Binary: true, Skipped: ext != ".bin",
		})
	}
}

// ---------------------------------------------------------------------
// Self-check: the model agrees with the extractor and resolver.

func TestGeneratedRepoMatchesExtractAndResolve(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := genRepoGen(genRepoOpts{Junk: true}).Draw(t, "repo")
		src := r.Sources()
		var results []FileResult
		var gotSyms []expSymbol
		for _, p := range r.ValidPaths() {
			res := Extract(DetectLang(p), p, src[p])
			if len(res.Errors) > 0 {
				t.Fatalf("%s: unexpected errors %v\n%s", p, res.Errors, src[p])
			}
			for _, s := range res.Symbols {
				gotSyms = append(gotSyms, expSymbol{p, s.Kind, s.Qualified, s.Parent})
			}
			results = append(results, res)
		}
		want := r.ExpectedSymbols()
		sort.Slice(gotSyms, func(i, j int) bool {
			a, b := gotSyms[i], gotSyms[j]
			if a.Path != b.Path {
				return a.Path < b.Path
			}
			if a.Qualified != b.Qualified {
				return a.Qualified < b.Qualified
			}
			return a.Kind < b.Kind
		})
		if fmt.Sprint(gotSyms) != fmt.Sprint(want) {
			t.Fatalf("symbols\n got %v\nwant %v", gotSyms, want)
		}
		for _, j := range r.Junk {
			l := DetectLang(j.Path)
			if !j.Skipped || j.Binary {
				continue
			}
			if res := Extract(l, j.Path, j.Content); len(res.Errors) == 0 {
				t.Fatalf("%s: syntax error not reported", j.Path)
			}
		}

		res := Resolve("gen", results, nil)
		names := map[string]string{}
		for _, s := range res.Symbols {
			names[s.BID] = s.Symbol.Qualified
		}
		var got []string
		for _, rel := range res.Relations {
			e := expRelation{Type: rel.Type, FromPath: rel.From.Path, ToPath: rel.To.Path, Confidence: rel.Confidence}
			if rel.From.Kind == NodeSymbol {
				e.FromQ = names[rel.From.BID]
				e.ToQ = names[rel.To.BID]
			}
			got = append(got, e.String())
		}
		sort.Strings(got)
		var wantRels []string
		for _, e := range r.ExpectedRelations() {
			wantRels = append(wantRels, e.String())
		}
		if strings.Join(got, "\n") != strings.Join(wantRels, "\n") {
			t.Fatalf("relations\n got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantRels, "\n"))
		}
		if res.Ambiguous != r.ExpectedAmbiguous() {
			t.Fatalf("ambiguous = %d, want %d", res.Ambiguous, r.ExpectedAmbiguous())
		}
	})
}

func TestGeneratedRepoWritesAndWalks(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := genRepoGen(genRepoOpts{Junk: true}).Draw(t, "repo")
		dir, err := os.MkdirTemp("", "codegraph-gen")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		if err := r.Write(dir); err != nil {
			t.Fatal(err)
		}
		files, _, err := Walk(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range files {
			got = append(got, f.Path)
		}
		if strings.Join(got, ",") != strings.Join(r.AllPaths(), ",") {
			t.Fatalf("walked %v, want %v", got, r.AllPaths())
		}
	})
}
