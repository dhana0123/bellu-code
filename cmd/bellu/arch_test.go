package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Architecture test (Requirement 12.4, design step 6): the single-process
// `serve` never constructs a tschild.Supervisor or a proxy handler. The check
// is syntactic: no non-test file in cmd/bellu may import internal/tschild or
// internal/proxy.
func TestServeHasNoTSChildOrProxy(t *testing.T) {
	const mod = "github.com/dhana0123/bellu-code/"
	banned := []string{mod + "internal/tschild", mod + "internal/proxy"}
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob: %v (%d files)", err, len(files))
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		local := map[string]bool{}
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			for _, b := range banned {
				if p == b || strings.HasPrefix(p, b+"/") {
					t.Errorf("%s imports %s", name, p)
					n := filepath.Base(p)
					if im.Name != nil {
						n = im.Name.Name
					}
					local[n] = true
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "tschild" || id.Name == "proxy" || local[id.Name]) {
					t.Errorf("%s: uses %s.%s", name, id.Name, sel.Sel.Name)
				}
			}
			return true
		})
	}
}
