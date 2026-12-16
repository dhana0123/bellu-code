package codegraph

import (
	"embed"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

// Lang names a source language by the identifier the code graph stores in
// code_file entities. The empty Lang means the file extension is unknown.
type Lang string

// Phase 1 languages with tree-sitter symbol extraction (Requirement 14.4).
const (
	LangGo         Lang = "go"
	LangTypeScript Lang = "typescript"
	LangTSX        Lang = "tsx"
	LangJavaScript Lang = "javascript"
	LangPython     Lang = "python"
	LangRust       Lang = "rust"
	LangJava       Lang = "java"
)

//go:embed queries/*.scm
var queryFS embed.FS

// langSpec ties a Lang to its grammar name and its query file.
type langSpec struct {
	grammar string
	query   string
}

var langSpecs = map[Lang]langSpec{
	LangGo:         {"go", "queries/go.scm"},
	LangTypeScript: {"typescript", "queries/typescript.scm"},
	LangTSX:        {"tsx", "queries/tsx.scm"},
	LangJavaScript: {"javascript", "queries/javascript.scm"},
	LangPython:     {"python", "queries/python.scm"},
	LangRust:       {"rust", "queries/rust.scm"},
	LangJava:       {"java", "queries/java.scm"},
}

var extLangs = map[string]Lang{
	".go":   LangGo,
	".ts":   LangTypeScript,
	".mts":  LangTypeScript,
	".cts":  LangTypeScript,
	".tsx":  LangTSX,
	".js":   LangJavaScript,
	".jsx":  LangJavaScript,
	".mjs":  LangJavaScript,
	".cjs":  LangJavaScript,
	".py":   LangPython,
	".pyi":  LangPython,
	".rs":   LangRust,
	".java": LangJava,
}

// DetectLang returns the Phase 1 language of path by its extension, or the
// empty Lang when the file gets a file entity only.
func DetectLang(path string) Lang {
	return extLangs[strings.ToLower(filepath.Ext(path))]
}

// Supported reports whether l has tree-sitter symbol extraction.
func (l Lang) Supported() bool {
	_, ok := langSpecs[l]
	return ok
}

// Languages returns the Phase 1 languages in a fixed order.
func Languages() []Lang {
	return []Lang{LangGo, LangTypeScript, LangTSX, LangJavaScript, LangPython, LangRust, LangJava}
}

// compiled is a grammar with its compiled query, built once per process.
type compiled struct {
	entry *grammars.LangEntry
	lang  *gotreesitter.Language
	query *gotreesitter.Query
	err   error
}

var (
	compileMu sync.Mutex
	compiles  = map[Lang]*compiled{}
)

func loadLang(l Lang) (*compiled, error) {
	spec, ok := langSpecs[l]
	if !ok {
		return nil, fmt.Errorf("codegraph: language %q has no extractor", l)
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	if c, ok := compiles[l]; ok {
		return c, c.err
	}
	c := &compiled{}
	compiles[l] = c
	c.entry = grammars.DetectLanguageByName(spec.grammar)
	if c.entry == nil || c.entry.Language == nil {
		c.err = fmt.Errorf("codegraph: grammar %q is not available", spec.grammar)
		return c, c.err
	}
	c.lang = c.entry.Language()
	src, err := queryFS.ReadFile(spec.query)
	if err != nil {
		c.err = err
		return c, c.err
	}
	c.query, c.err = gotreesitter.NewQuery(string(src), c.lang)
	if c.err != nil {
		c.err = fmt.Errorf("codegraph: compile %s: %w", spec.query, c.err)
	}
	return c, c.err
}

// GrammarVersion identifies the grammar and query set of l for cache keys.
func GrammarVersion(l Lang) string {
	return string(l) + "@" + grammarRelease
}

// grammarRelease is the gotreesitter release the queries were written against.
// Bump it together with extractorVersion when queries or the module change.
const grammarRelease = "v0.59.0"

// ExtractorVersion identifies the extraction logic and query files.
const ExtractorVersion = "1"
