package codegraph

import (
	"path"
	"sort"
	"strings"
)

// Node kinds an Endpoint can name. They match the entity kinds the batch
// assembly writes.
const (
	NodeFile    = "code_file"
	NodeSymbol  = "code_symbol"
	NodePackage = "package"
)

// Relation types the resolver emits.
const (
	RelImports    = "imports"
	RelCalls      = RefCalls
	RelInherits   = RefInherits
	RelImplements = RefImplements
)

// Endpoint names one end of a resolved relation. Path is set for a file or a
// symbol, BID for a symbol, Package for a manifest package.
type Endpoint struct {
	Kind    string
	Path    string
	BID     string
	Package string
}

// Relation is a resolved reference between two code-graph nodes.
type Relation struct {
	Type       string
	From, To   Endpoint
	Confidence Confidence
	Method     Method
	// Line is the smallest source line that produced the relation.
	Line int
}

// ResolvedSymbol is a symbol of the repository with its stable id.
type ResolvedSymbol struct {
	BID    string
	Path   string
	Symbol Symbol
	// ParentBID is the id of the enclosing symbol, empty for a top-level one.
	ParentBID string
}

// Resolution is the cross-file result for a whole repository.
type Resolution struct {
	Symbols   []ResolvedSymbol
	Relations []Relation
	// Ambiguous counts references whose name matched more than one candidate.
	// They are not linked (Requirement 14.6).
	Ambiguous int
}

type symRec struct {
	bid  string
	path string
	sym  Symbol
}

// importBinding is one local name an import introduces in a file.
type importBinding struct {
	local    string // name used in the file; empty for a wildcard
	member   string // imported member name; empty for a module binding
	files    []string
	module   bool // local names the module itself
	wildcard bool // every top-level name of files is visible
}

type fileCtx struct {
	res      FileResult
	bindings []importBinding
	external map[string]bool // local names bound to something outside the repo
}

type resolver struct {
	repoID   string
	files    map[string]*fileCtx
	paths    []string
	byFile   map[string][]*symRec
	byName   map[string][]*symRec
	byQual   map[string]map[string][]*symRec
	packages []string
	dirs     map[string][]string
}

// Resolve links the references of all files of one repository. A target
// found through a same-file definition or an explicitly imported symbol gets
// confidence extracted; a name that exists exactly once elsewhere in the
// repository gets inferred; a name with several candidates is counted in
// Resolution.Ambiguous and not linked. Imports resolve to repository files or
// to manifest packages. The result depends only on the arguments, not on
// their order.
func Resolve(repoID string, files []FileResult, packages []string) Resolution {
	r := &resolver{
		repoID: repoID,
		files:  map[string]*fileCtx{},
		byFile: map[string][]*symRec{},
		byName: map[string][]*symRec{},
		byQual: map[string]map[string][]*symRec{},
		dirs:   map[string][]string{},
	}
	for _, f := range files {
		f.Path = normPath(f.Path)
		r.files[f.Path] = &fileCtx{res: f, external: map[string]bool{}}
		r.paths = append(r.paths, f.Path)
	}
	sort.Strings(r.paths)
	for _, p := range packages {
		if p = strings.TrimSpace(p); p != "" {
			r.packages = append(r.packages, p)
		}
	}
	sort.Strings(r.packages)
	for _, p := range r.paths {
		d := path.Dir(p)
		if d == "." {
			d = ""
		}
		r.dirs[d] = append(r.dirs[d], p)
	}

	var out Resolution
	for _, p := range r.paths {
		fc := r.files[p]
		syms := append([]Symbol(nil), fc.res.Symbols...)
		sort.SliceStable(syms, func(i, j int) bool {
			if syms[i].Qualified != syms[j].Qualified {
				return syms[i].Qualified < syms[j].Qualified
			}
			return syms[i].Kind < syms[j].Kind
		})
		r.byQual[p] = map[string][]*symRec{}
		for _, s := range syms {
			rec := &symRec{bid: SymbolBID(repoID, p, s.Kind, s.Qualified), path: p, sym: s}
			r.byFile[p] = append(r.byFile[p], rec)
			r.byName[s.Name] = append(r.byName[s.Name], rec)
			r.byQual[p][s.Qualified] = append(r.byQual[p][s.Qualified], rec)
		}
	}
	for _, p := range r.paths {
		for _, rec := range r.byFile[p] {
			rs := ResolvedSymbol{BID: rec.bid, Path: p, Symbol: rec.sym}
			if rec.sym.Parent != "" {
				if ps := r.byQual[p][rec.sym.Parent]; len(ps) > 0 {
					rs.ParentBID = ps[0].bid
				}
			}
			out.Symbols = append(out.Symbols, rs)
		}
	}

	acc := map[relKey]*Relation{}
	add := func(rel Relation) {
		k := relKey{rel.Type, rel.From, rel.To}
		if old, ok := acc[k]; ok {
			if rel.Confidence == ConfExtracted && old.Confidence != ConfExtracted {
				old.Confidence, old.Method = rel.Confidence, rel.Method
			}
			if rel.Line > 0 && (old.Line == 0 || rel.Line < old.Line) {
				old.Line = rel.Line
			}
			return
		}
		c := rel
		acc[k] = &c
	}

	for _, p := range r.paths {
		fc := r.files[p]
		r.bindImports(fc, add)
		for _, ref := range fc.res.Refs {
			from := r.enclosing(p, ref.From)
			if from == nil {
				continue
			}
			cands, conf, amb := r.target(fc, ref, from)
			if amb {
				out.Ambiguous++
				continue
			}
			if len(cands) != 1 {
				continue
			}
			to := cands[0]
			if to == from && ref.Kind != RefCalls {
				continue
			}
			add(Relation{
				Type:       ref.Kind,
				From:       Endpoint{Kind: NodeSymbol, Path: from.path, BID: from.bid},
				To:         Endpoint{Kind: NodeSymbol, Path: to.path, BID: to.bid},
				Confidence: conf, Method: conf.Method(), Line: ref.Line,
			})
		}
	}
	for _, rel := range acc {
		out.Relations = append(out.Relations, *rel)
	}
	sort.Slice(out.Relations, func(i, j int) bool {
		a, b := out.Relations[i], out.Relations[j]
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		if x, y := endKey(a.From), endKey(b.From); x != y {
			return x < y
		}
		return endKey(a.To) < endKey(b.To)
	})
	return out
}

type relKey struct {
	typ      string
	from, to Endpoint
}

func endKey(e Endpoint) string {
	return e.Kind + "\x00" + e.Path + "\x00" + e.BID + "\x00" + e.Package
}

// enclosing finds the symbol a reference belongs to. A reference whose
// container is a scope without a symbol (an impl block) belongs to the nearest
// symbol above it; a file-level reference has none.
func (r *resolver) enclosing(p, qualified string) *symRec {
	for q := qualified; q != ""; {
		if recs := r.byQual[p][q]; len(recs) > 0 {
			return recs[0]
		}
		i := strings.LastIndex(q, ".")
		if i < 0 {
			break
		}
		q = q[:i]
	}
	return nil
}

func kindOK(refKind, symKind string) bool {
	switch refKind {
	case RefInherits, RefImplements:
		return symKind == KindClass || symKind == KindInterface || symKind == KindType
	}
	return true
}

func filterKind(recs []*symRec, refKind string) []*symRec {
	var out []*symRec
	for _, c := range recs {
		if kindOK(refKind, c.sym.Kind) {
			out = append(out, c)
		}
	}
	return out
}

var selfRecv = map[string]bool{"this": true, "self": true, "cls": true, "Self": true}

// target resolves one reference. It returns the single candidate with its
// confidence, or amb=true when the name is ambiguous, or nothing.
func (r *resolver) target(fc *fileCtx, ref Ref, from *symRec) (cands []*symRec, conf Confidence, amb bool) {
	p := from.path
	one := func(recs []*symRec, c Confidence) ([]*symRec, Confidence, bool, bool) {
		recs = filterKind(recs, ref.Kind)
		switch {
		case len(recs) == 1:
			return recs, c, false, true
		case len(recs) > 1:
			return nil, c, true, true
		}
		return nil, c, false, false
	}

	// Calls through this/self stay inside the enclosing type.
	if ref.Kind == RefCalls && selfRecv[ref.Recv] {
		encl := from.sym.Parent
		if from.sym.Kind == KindClass || from.sym.Kind == KindInterface {
			encl = from.sym.Qualified
		}
		if encl != "" {
			if c, cf, a, ok := one(r.byQual[p][encl+"."+ref.Name], ConfExtracted); ok {
				return c, cf, a
			}
		}
	}

	// A receiver or name bound by an import resolves through the imported files.
	if ref.Recv != "" {
		if fc.external[ref.Recv] {
			return nil, "", false
		}
		for _, b := range fc.bindings {
			if b.local == "" || b.local != ref.Recv {
				continue
			}
			var recs []*symRec
			for _, f := range b.files {
				if b.module {
					for _, s := range r.byFile[f] {
						if s.sym.Name == ref.Name && s.sym.Parent == "" {
							recs = append(recs, s)
						}
					}
				} else {
					recs = append(recs, r.byQual[f][b.member+"."+ref.Name]...)
				}
			}
			if c, cf, a, ok := one(recs, ConfExtracted); ok {
				return c, cf, a
			}
		}
	}

	// Same-file definition.
	if ref.Recv == "" || !r.isLocal(fc, ref.Recv) {
		var recs []*symRec
		for _, s := range r.byFile[p] {
			if s.sym.Name == ref.Name {
				recs = append(recs, s)
			}
		}
		recs = filterKind(recs, ref.Kind)
		if ref.Recv == "" {
			var kept []*symRec
			for _, s := range recs {
				if s.sym.Kind != KindMethod || s.sym.Parent == from.sym.Parent {
					kept = append(kept, s)
				}
			}
			recs = kept
		}
		if len(recs) > 1 {
			var same []*symRec
			for _, s := range recs {
				if s.sym.Parent == from.sym.Parent {
					same = append(same, s)
				}
			}
			if len(same) == 1 {
				recs = same
			}
		}
		if c, cf, a, ok := one(recs, ConfExtracted); ok {
			return c, cf, a
		}
	}

	// Bare name bound by an import.
	if ref.Recv == "" {
		var recs []*symRec
		for _, b := range fc.bindings {
			switch {
			case b.wildcard:
				for _, f := range b.files {
					for _, s := range r.byFile[f] {
						if s.sym.Name == ref.Name && s.sym.Parent == "" {
							recs = append(recs, s)
						}
					}
				}
			case !b.module && b.local == ref.Name:
				for _, f := range b.files {
					for _, s := range r.byFile[f] {
						if s.sym.Name == b.member && s.sym.Parent == "" {
							recs = append(recs, s)
						}
					}
				}
			}
		}
		if c, cf, a, ok := one(dedupe(recs), ConfExtracted); ok {
			return c, cf, a
		}
		if fc.external[ref.Name] {
			return nil, "", false
		}
	}

	// Unique name elsewhere in the repository.
	var others []*symRec
	for _, s := range r.byName[ref.Name] {
		if s.path != p {
			others = append(others, s)
		}
	}
	if c, cf, a, ok := one(others, ConfInferred); ok {
		return c, cf, a
	}
	return nil, "", false
}

func (r *resolver) isLocal(fc *fileCtx, name string) bool {
	if fc.external[name] {
		return true
	}
	for _, b := range fc.bindings {
		if b.local == name {
			return true
		}
	}
	return false
}

func dedupe(recs []*symRec) []*symRec {
	seen := map[*symRec]bool{}
	var out []*symRec
	for _, s := range recs {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// bindImports resolves the imports of one file, records the names they
// introduce, and emits the file-to-file and file-to-package relations.
func (r *resolver) bindImports(fc *fileCtx, add func(Relation)) {
	from := Endpoint{Kind: NodeFile, Path: fc.res.Path}
	for _, imp := range fc.res.Imports {
		b, ok := r.resolveImport(fc.res, imp)
		local := localName(imp)
		if !ok {
			if pkg := r.matchPackage(imp.Path); pkg != "" {
				add(Relation{Type: RelImports, From: from, To: Endpoint{Kind: NodePackage, Package: pkg},
					Confidence: ConfExtracted, Method: MethodCodeExtracted, Line: imp.Line})
			}
			if local != "" && local != "_" && local != "." {
				fc.external[local] = true
			}
			continue
		}
		for _, f := range b.files {
			if f == fc.res.Path {
				continue
			}
			add(Relation{Type: RelImports, From: from, To: Endpoint{Kind: NodeFile, Path: f},
				Confidence: ConfExtracted, Method: MethodCodeExtracted, Line: imp.Line})
		}
		fc.bindings = append(fc.bindings, b)
	}
}

// localName is the name an import introduces in the importing file.
func localName(imp Import) string {
	if imp.Alias != "" {
		return imp.Alias
	}
	if imp.Name != "" {
		return imp.Name
	}
	s := strings.TrimRight(imp.Path, "/")
	s = strings.ReplaceAll(s, "::", "/")
	s = strings.ReplaceAll(s, ".", "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// matchPackage returns the manifest package an import path belongs to.
func (r *resolver) matchPackage(spec string) string {
	if spec == "" || strings.HasPrefix(spec, ".") {
		return ""
	}
	norm := func(s string) string {
		return strings.ToLower(strings.NewReplacer("-", "_", "::", "/", ".", "/").Replace(s))
	}
	ns := norm(spec)
	best := ""
	for _, pkg := range r.packages {
		np := norm(pkg)
		if ns == np || strings.HasPrefix(ns, np+"/") {
			if len(pkg) > len(best) {
				best = pkg
			}
		}
	}
	if best == "" && strings.HasPrefix(spec, "@") {
		return ""
	}
	return best
}

// resolveImport maps an import to repository files. ok is false when the
// import does not resolve to any repository file.
func (r *resolver) resolveImport(f FileResult, imp Import) (importBinding, bool) {
	local := localName(imp)
	if local == "_" || local == "." {
		local = ""
	}
	switch f.Lang {
	case LangGo:
		files := r.goPackage(imp.Path)
		if len(files) == 0 {
			return importBinding{}, false
		}
		if imp.Alias == "." {
			return importBinding{files: files, wildcard: true}, true
		}
		return importBinding{local: local, files: files, module: true}, true
	case LangJavaScript, LangTypeScript, LangTSX:
		files := r.jsModule(f.Path, imp.Path)
		if len(files) == 0 {
			return importBinding{}, false
		}
		if imp.Name != "" {
			return importBinding{local: local, member: imp.Name, files: files}, true
		}
		return importBinding{local: local, files: files, module: true}, true
	case LangPython:
		return r.pyImport(f.Path, imp, local)
	case LangRust:
		return r.stemImport(imp, local, LangRust, "::")
	case LangJava:
		return r.javaImport(imp, local)
	}
	return importBinding{}, false
}

var jsExts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts"}

func (r *resolver) has(p string) bool { _, ok := r.files[p]; return ok }

func (r *resolver) jsModule(from, spec string) []string {
	if !strings.HasPrefix(spec, ".") {
		return nil
	}
	base := path.Join(path.Dir(from), spec)
	cands := []string{base}
	trim := base
	for _, e := range []string{".js", ".jsx", ".mjs", ".cjs"} {
		if strings.HasSuffix(base, e) {
			trim = strings.TrimSuffix(base, e)
		}
	}
	for _, b := range []string{base, trim} {
		for _, e := range jsExts {
			cands = append(cands, b+e)
		}
		for _, e := range jsExts {
			cands = append(cands, b+"/index"+e)
		}
	}
	for _, c := range cands {
		if r.has(c) && r.files[c].res.Lang != "" {
			return []string{c}
		}
	}
	return nil
}

// goPackage returns the files of the repository directory that the import
// path ends with. The longest matching directory wins.
func (r *resolver) goPackage(spec string) []string {
	best := ""
	found := false
	for d, files := range r.dirs {
		if d == "" || !(spec == d || strings.HasSuffix(spec, "/"+d)) {
			continue
		}
		hasGo := false
		for _, f := range files {
			hasGo = hasGo || r.files[f].res.Lang == LangGo
		}
		if hasGo && (!found || len(d) > len(best)) {
			best, found = d, true
		}
	}
	if !found {
		return nil
	}
	var out []string
	for _, f := range r.dirs[best] {
		if r.files[f].res.Lang == LangGo {
			out = append(out, f)
		}
	}
	return out
}

// findStem returns the file of language lang whose extensionless path equals
// want or ends with "/"+want. A directory module file (__init__, mod, index)
// stands for its directory. Several equally good matches are ambiguous.
func (r *resolver) findStem(want string, lang Lang) (file string, amb bool) {
	if want == "" {
		return "", false
	}
	var exact, suffix []string
	for _, p := range r.paths {
		if r.files[p].res.Lang != lang {
			continue
		}
		stem := strings.TrimSuffix(p, path.Ext(p))
		switch path.Base(stem) {
		case "__init__", "mod":
			stem = path.Dir(stem)
		}
		switch {
		case stem == want:
			exact = append(exact, p)
		case strings.HasSuffix(stem, "/"+want):
			suffix = append(suffix, p)
		}
	}
	for _, set := range [][]string{exact, suffix} {
		switch len(set) {
		case 0:
			continue
		case 1:
			return set[0], false
		}
		return "", true
	}
	return "", false
}

func (r *resolver) pyImport(from string, imp Import, local string) (importBinding, bool) {
	spec := imp.Path
	dots := len(spec) - len(strings.TrimLeft(spec, "."))
	rest := strings.ReplaceAll(strings.TrimLeft(spec, "."), ".", "/")
	find := func(mod string) string {
		if dots > 0 {
			d := path.Dir(from)
			for i := 1; i < dots; i++ {
				d = path.Dir(d)
			}
			base := path.Join(d, mod)
			for _, c := range []string{base + ".py", base + ".pyi", base + "/__init__.py"} {
				if r.has(c) {
					return c
				}
			}
			return ""
		}
		f, _ := r.findStem(mod, LangPython)
		return f
	}
	join := func(a, b string) string {
		if a == "" {
			return b
		}
		return a + "/" + b
	}
	if imp.Name != "" {
		if f := find(join(rest, imp.Name)); f != "" {
			return importBinding{local: local, files: []string{f}, module: true}, true
		}
		if f := find(rest); f != "" && (rest != "" || dots > 0) {
			return importBinding{local: local, member: imp.Name, files: []string{f}}, true
		}
		return importBinding{}, false
	}
	if f := find(rest); f != "" && rest != "" {
		return importBinding{local: local, files: []string{f}, module: true}, true
	}
	return importBinding{}, false
}

// stemImport resolves Rust style paths (crate::a::b) to module files.
func (r *resolver) stemImport(imp Import, local string, lang Lang, sep string) (importBinding, bool) {
	segs := strings.Split(imp.Path, sep)
	for len(segs) > 0 && (segs[0] == "crate" || segs[0] == "self" || segs[0] == "super" || segs[0] == "") {
		segs = segs[1:]
	}
	if len(segs) == 0 {
		return importBinding{}, false
	}
	mod := strings.Join(segs, "/")
	if imp.Name != "" {
		if f, _ := r.findStem(mod+"/"+imp.Name, lang); f != "" {
			return importBinding{local: local, files: []string{f}, module: true}, true
		}
		if f, _ := r.findStem(mod, lang); f != "" {
			return importBinding{local: local, member: imp.Name, files: []string{f}}, true
		}
		return importBinding{}, false
	}
	if f, _ := r.findStem(mod, lang); f != "" {
		return importBinding{local: local, files: []string{f}, module: true}, true
	}
	if len(segs) > 1 {
		if f, _ := r.findStem(strings.Join(segs[:len(segs)-1], "/"), lang); f != "" {
			m := segs[len(segs)-1]
			if imp.Alias != "" {
				return importBinding{local: imp.Alias, member: m, files: []string{f}}, true
			}
			return importBinding{local: m, member: m, files: []string{f}}, true
		}
	}
	return importBinding{}, false
}

// javaImport resolves a class import (a.b.C), a static member import and a
// package wildcard (a.b.*, reported as the package path).
func (r *resolver) javaImport(imp Import, local string) (importBinding, bool) {
	segs := strings.Split(imp.Path, ".")
	mod := strings.Join(segs, "/")
	if f := r.javaClass(mod); f != "" {
		cls := segs[len(segs)-1]
		if imp.Name != "" {
			return importBinding{local: local, member: imp.Name, files: []string{f}}, true
		}
		return importBinding{local: cls, member: cls, files: []string{f}}, true
	}
	// Package wildcard: every file of the directory.
	var files []string
	best := ""
	for d, fs := range r.dirs {
		if d == "" || !(d == mod || strings.HasSuffix(d, "/"+mod)) {
			continue
		}
		var js []string
		for _, f := range fs {
			if r.files[f].res.Lang == LangJava {
				js = append(js, f)
			}
		}
		if len(js) > 0 && (best == "" || len(d) < len(best)) {
			best, files = d, js
		}
	}
	if len(files) == 0 {
		return importBinding{}, false
	}
	return importBinding{files: files, wildcard: true}, true
}

func (r *resolver) javaClass(mod string) string {
	var hits []string
	for _, p := range r.paths {
		if r.files[p].res.Lang != LangJava {
			continue
		}
		stem := strings.TrimSuffix(p, ".java")
		if stem == mod || strings.HasSuffix(stem, "/"+mod) {
			hits = append(hits, p)
		}
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}
