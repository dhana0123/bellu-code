package codegraph

import (
	"fmt"
	"sort"
	"strings"

	"github.com/odvcencio/gotreesitter"
)

// Symbol kinds written to code_symbol entities (Requirement 14.5).
const (
	KindFunction  = "function"
	KindMethod    = "method"
	KindClass     = "class"
	KindInterface = "interface"
	KindType      = "type"
)

// Reference kinds. They match the relation kinds the resolver emits.
const (
	RefCalls      = "calls"
	RefInherits   = "inherits"
	RefImplements = "implements"
)

// Symbol is a definition found in one file.
type Symbol struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Qualified string `json:"qualified"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	// Parent is the qualified name of the enclosing symbol in the same file,
	// empty for a top-level symbol.
	Parent string `json:"parent,omitempty"`
}

// Import is one import binding of a file. Path is the module or package path
// as written, without quotes. Name is the imported member for a member import
// and empty for a whole-module import. Alias is the local name when renamed.
type Import struct {
	Path  string `json:"path"`
	Name  string `json:"name,omitempty"`
	Alias string `json:"alias,omitempty"`
	Line  int    `json:"line"`
}

// Ref is an unresolved reference from a symbol (or the file) to a name.
type Ref struct {
	Kind string `json:"kind"`
	// From is the qualified name of the enclosing symbol, empty for the file.
	From string `json:"from,omitempty"`
	Name string `json:"name"`
	// Recv is the receiver, qualifier or package text for a qualified call.
	Recv string `json:"recv,omitempty"`
	Line int    `json:"line"`
}

// FileResult is everything extracted from one file. It holds nothing from
// other files, so it can be cached by the SHA256 of the file content.
type FileResult struct {
	Path string `json:"path"`
	Lang Lang   `json:"lang,omitempty"`
	// Lines is the number of source lines. Build sets it; Extract does not.
	Lines   int      `json:"lines,omitempty"`
	Symbols []Symbol `json:"symbols,omitempty"`
	Imports []Import `json:"imports,omitempty"`
	Refs    []Ref    `json:"refs,omitempty"`
	// Errors lists syntax or extraction problems. A file with errors still
	// carries whatever could be extracted (Requirement 14.16).
	Errors []string `json:"errors,omitempty"`
}

// container is a definition or scope node found by a query.
type container struct {
	start, end uint32
	startLine  int
	endLine    int
	kind       string // symbol kind; empty for a scope
	name       string
	recv       string
	qualified  string
	parent     int // index into the sorted container slice, -1 for none
}

type rawRef struct {
	kind, name, recv string
	pos              uint32
	line             int
}

// Extract parses src as lang and returns the symbols, imports and references
// of the file. It is pure: the result depends only on its arguments. A lang
// without an extractor yields a result with no symbols. Syntax errors are
// recorded in Errors and never abort extraction.
func Extract(lang Lang, path string, src []byte) (res FileResult) {
	res = FileResult{Path: path, Lang: lang}
	if !lang.Supported() {
		return res
	}
	defer func() {
		if r := recover(); r != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("extraction panic: %v", r))
		}
	}()
	c, err := loadLang(lang)
	if err != nil {
		res.Errors = append(res.Errors, err.Error())
		return res
	}
	tree, err := c.entry.Parse(src)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil || tree == nil {
		res.Errors = append(res.Errors, fmt.Sprintf("parse failed: %v", err))
		return res
	}
	root := tree.RootNode()
	if root == nil {
		res.Errors = append(res.Errors, "parse failed: empty tree")
		return res
	}
	if root.HasError() {
		res.Errors = append(res.Errors, fmt.Sprintf("syntax error near line %d", firstErrorLine(root, c.lang)))
	}

	var (
		conts   []container
		seen    = map[[2]uint32]bool{}
		raws    []rawRef
		imports = map[uint32]*importAcc{}
	)
	for _, m := range c.query.Execute(tree) {
		var def, name, recv, imp, impPath, impName, impAlias *gotreesitter.Node
		var defKind string
		for _, cp := range m.Captures {
			switch {
			case strings.HasPrefix(cp.Name, "def."):
				def, defKind = cp.Node, strings.TrimPrefix(cp.Name, "def.")
			case cp.Name == "scope":
				def, defKind = cp.Node, ""
			case cp.Name == "name":
				name = cp.Node
			case cp.Name == "recv":
				recv = cp.Node
			case cp.Name == "import":
				imp = cp.Node
			case cp.Name == "import.path":
				impPath = cp.Node
			case cp.Name == "import.name":
				impName = cp.Node
			case cp.Name == "import.alias":
				impAlias = cp.Node
			case cp.Name == "call.name":
				raws = append(raws, rawRef{kind: RefCalls, name: cp.Node.Text(src), pos: cp.Node.StartByte(), line: line(cp.Node)})
			case cp.Name == "inherits.name":
				raws = append(raws, rawRef{kind: RefInherits, name: cp.Node.Text(src), pos: cp.Node.StartByte(), line: line(cp.Node)})
			case cp.Name == "implements.name":
				raws = append(raws, rawRef{kind: RefImplements, name: cp.Node.Text(src), pos: cp.Node.StartByte(), line: line(cp.Node)})
			}
		}
		// Receivers of calls attach to the call.name capture of the same match.
		for _, cp := range m.Captures {
			if cp.Name == "call.recv" && len(raws) > 0 {
				if last := &raws[len(raws)-1]; last.kind == RefCalls && last.recv == "" {
					last.recv = cleanText(cp.Node.Text(src))
				}
			}
		}
		if def != nil && name != nil {
			key := [2]uint32{def.StartByte(), def.EndByte()}
			if !seen[key] {
				seen[key] = true
				ct := container{
					start: def.StartByte(), end: def.EndByte(),
					startLine: line(def), endLine: endLine(def),
					kind: defKind, name: cleanText(name.Text(src)), parent: -1,
				}
				if recv != nil {
					ct.recv = cleanText(recv.Text(src))
				}
				if ct.name != "" {
					conts = append(conts, ct)
				}
			}
		}
		if imp != nil && impPath != nil {
			acc := imports[imp.StartByte()]
			if acc == nil {
				acc = &importAcc{line: line(imp), star: strings.Contains(imp.Text(src), "*")}
				imports[imp.StartByte()] = acc
			}
			b := binding{path: cleanPath(impPath.Text(src))}
			if impName != nil {
				b.name = cleanText(impName.Text(src))
			}
			if impAlias != nil {
				b.alias = cleanText(impAlias.Text(src))
			}
			acc.add(b)
		}
	}

	res.Symbols, res.Refs = assemble(conts, raws)
	if lang == LangJavaScript || lang == LangTypeScript || lang == LangTSX {
		// require("m") is reported as an import, not as a call.
		kept := res.Refs[:0]
		for _, r := range res.Refs {
			if r.Kind != RefCalls || r.Name != "require" || r.Recv != "" {
				kept = append(kept, r)
			}
		}
		res.Refs = kept
	}
	for _, k := range sortedKeys(imports) {
		res.Imports = append(res.Imports, imports[k].emit(lang)...)
	}
	sort.SliceStable(res.Imports, func(i, j int) bool {
		a, b := res.Imports[i], res.Imports[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Alias < b.Alias
	})
	return res
}

type binding struct{ path, name, alias string }

// importAcc gathers the bindings that queries report for one import statement.
type importAcc struct {
	line     int
	star     bool
	bindings []binding
}

func (a *importAcc) add(b binding) {
	for _, x := range a.bindings {
		if x == b {
			return
		}
	}
	a.bindings = append(a.bindings, b)
}

// emit turns the bindings of one import statement into Imports. A binding
// with only a path is dropped when the statement has a named binding for the
// same path, because queries report the bare path for every statement.
// A Java wildcard import (`a.b.*`) imports the package a.b and no members.
func (a *importAcc) emit(lang Lang) []Import {
	named := map[string]bool{}
	for _, b := range a.bindings {
		if b.name != "" || b.alias != "" {
			named[b.path] = true
		}
	}
	var out []Import
	for _, b := range a.bindings {
		if b.name == "" && b.alias == "" && named[b.path] {
			continue
		}
		if a.star && lang == LangJava && b.name != "" {
			b.path, b.name = b.path+"."+b.name, ""
		}
		imp := Import{Path: b.path, Name: b.name, Alias: b.alias, Line: a.line}
		dup := false
		for _, o := range out {
			dup = dup || o == imp
		}
		if !dup {
			out = append(out, imp)
		}
	}
	return out
}

func sortedKeys(m map[uint32]*importAcc) []uint32 {
	keys := make([]uint32, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// assemble nests the containers, qualifies their names and attaches each raw
// reference to its innermost container.
func assemble(conts []container, raws []rawRef) ([]Symbol, []Ref) {
	sort.SliceStable(conts, func(i, j int) bool {
		if conts[i].start != conts[j].start {
			return conts[i].start < conts[j].start
		}
		return conts[i].end > conts[j].end
	})
	var stack []int
	for i := range conts {
		for len(stack) > 0 && conts[stack[len(stack)-1]].end <= conts[i].start {
			stack = stack[:len(stack)-1]
		}
		if len(stack) > 0 {
			conts[i].parent = stack[len(stack)-1]
		}
		stack = append(stack, i)
		ct := &conts[i]
		switch {
		case ct.recv != "":
			ct.qualified = ct.recv + "." + ct.name
		case ct.parent >= 0:
			ct.qualified = conts[ct.parent].qualified + "." + ct.name
		default:
			ct.qualified = ct.name
		}
		if ct.kind == KindFunction && ct.parent >= 0 {
			if p := conts[ct.parent]; p.kind == "" || p.kind == KindClass || p.kind == KindInterface {
				ct.kind = KindMethod
			}
		}
	}

	// Merge definitions that share kind and qualified name (overloads, Go
	// init functions) so symbol ids stay unique.
	type key struct{ kind, q string }
	index := map[key]int{}
	var symbols []Symbol
	for _, ct := range conts {
		if ct.kind == "" {
			continue
		}
		k := key{ct.kind, ct.qualified}
		if i, ok := index[k]; ok {
			if ct.endLine > symbols[i].EndLine {
				symbols[i].EndLine = ct.endLine
			}
			continue
		}
		index[k] = len(symbols)
		symbols = append(symbols, Symbol{
			Name: ct.name, Kind: ct.kind, Qualified: ct.qualified,
			StartLine: ct.startLine, EndLine: ct.endLine,
		})
	}
	// Parents are only recorded when the parent is itself a symbol of the file.
	known := map[string]bool{}
	for _, s := range symbols {
		known[s.Qualified] = true
	}
	parentOf := map[string]string{}
	for _, ct := range conts {
		if ct.kind == "" {
			continue
		}
		p := ""
		switch {
		case ct.recv != "":
			p = ct.recv
		case ct.parent >= 0:
			p = conts[ct.parent].qualified
		}
		if p != "" && known[p] && p != ct.qualified {
			if _, ok := parentOf[ct.qualified]; !ok {
				parentOf[ct.qualified] = p
			}
		}
	}
	for i := range symbols {
		symbols[i].Parent = parentOf[symbols[i].Qualified]
	}
	sort.SliceStable(symbols, func(i, j int) bool {
		a, b := symbols[i], symbols[j]
		if a.StartLine != b.StartLine {
			return a.StartLine < b.StartLine
		}
		if a.Qualified != b.Qualified {
			return a.Qualified < b.Qualified
		}
		return a.Kind < b.Kind
	})

	// A query may report the same call twice, with and without its receiver.
	withRecv := map[uint32]bool{}
	for _, r := range raws {
		if r.recv != "" {
			withRecv[r.pos] = true
		}
	}
	var refs []Ref
	dup := map[Ref]bool{}
	for _, r := range raws {
		if r.name == "" || (r.recv == "" && withRecv[r.pos]) {
			continue
		}
		from := ""
		if i := innermost(conts, r.pos); i >= 0 {
			from = conts[i].qualified
			if r.kind == RefCalls && conts[i].kind == "" {
				// A call directly in an impl block belongs to the type.
				from = conts[i].qualified
			}
		}
		ref := Ref{Kind: r.kind, From: from, Name: cleanText(r.name), Recv: r.recv, Line: r.line}
		k := ref
		k.Line = 0
		if dup[k] {
			continue
		}
		dup[k] = true
		refs = append(refs, ref)
	}
	sort.SliceStable(refs, func(i, j int) bool {
		a, b := refs[i], refs[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.From != b.From {
			return a.From < b.From
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Recv < b.Recv
	})
	return symbols, refs
}

// innermost returns the index of the smallest container holding pos, or -1.
func innermost(conts []container, pos uint32) int {
	best := -1
	for i, ct := range conts {
		if ct.start <= pos && pos < ct.end {
			if best < 0 || ct.end-ct.start <= conts[best].end-conts[best].start {
				best = i
			}
		}
	}
	return best
}

func line(n *gotreesitter.Node) int    { return int(n.StartPoint().Row) + 1 }
func endLine(n *gotreesitter.Node) int { return int(n.EndPoint().Row) + 1 }

func firstErrorLine(n *gotreesitter.Node, lang *gotreesitter.Language) int {
	var walk func(*gotreesitter.Node) int
	walk = func(x *gotreesitter.Node) int {
		if x == nil || !x.HasError() {
			return 0
		}
		if x.IsError() || x.IsMissing() {
			return line(x)
		}
		for i := 0; i < x.ChildCount(); i++ {
			if l := walk(x.Child(i)); l > 0 {
				return l
			}
		}
		return line(x)
	}
	if l := walk(n); l > 0 {
		return l
	}
	return 1
}

// cleanText collapses whitespace so multi-line receivers stay one token run.
func cleanText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// cleanPath removes the quotes around a string-literal import path.
func cleanPath(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"'`")
	return strings.Join(strings.Fields(s), "")
}
