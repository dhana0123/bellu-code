package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
	"github.com/google/jsonschema-go/jsonschema"
)

const (
	defaultSearchLimit   = 100
	defaultSearchTimeout = 30 * time.Second
	maxLineChars         = 2000
)

// ---- schema helpers (shared by the file tools) ----

func fsObject(props map[string]*jsonschema.Schema, required ...string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "object", Properties: props, Required: required}
}

func fsString(desc string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "string", Description: desc}
}

func fsInt(desc string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "integer", Description: desc}
}

func fsBool(desc string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "boolean", Description: desc}
}

// fsDecode unmarshals tool input into v. Empty input decodes as `{}`.
func fsDecode(input json.RawMessage, v any) error {
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(input, v); err != nil {
		return fmt.Errorf("arguments are not valid JSON: %w", err)
	}
	return nil
}

// fsPathTarget resolves a path input into a permission target.
func fsPathTarget(p *Paths, path string) (Target, error) {
	abs, outside, err := p.Resolve(path)
	if err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetPath, Value: abs, Outside: outside}, nil
}

// fsDisplay shows a resolved path relative to the project root when inside it.
func fsDisplay(p *Paths, abs string) string {
	if within(p.root, abs) {
		if rel, err := filepath.Rel(p.root, abs); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return abs
}

// fsOptionalPath treats the strings "undefined" and "null", which some models
// send for an omitted argument, as unset.
func fsOptionalPath(s string) string {
	if s == "undefined" || s == "null" {
		return ""
	}
	return s
}

// fsLocks serializes mutations of the same file between concurrent tool calls.
var fsLocks sync.Map // abs path -> *sync.Mutex

// fsLock locks the given paths in sorted order and returns the unlock func.
func fsLock(paths ...string) func() {
	uniq := map[string]bool{}
	for _, p := range paths {
		uniq[p] = true
	}
	keys := make([]string, 0, len(uniq))
	for k := range uniq {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	held := make([]*sync.Mutex, 0, len(keys))
	for _, k := range keys {
		m, _ := fsLocks.LoadOrStore(k, &sync.Mutex{})
		mu := m.(*sync.Mutex)
		mu.Lock()
		held = append(held, mu)
	}
	return func() {
		for i := len(held) - 1; i >= 0; i-- {
			held[i].Unlock()
		}
	}
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// fsSplitBOM separates a leading UTF-8 byte order mark from the text.
func fsSplitBOM(b []byte) (text string, bom bool) {
	if bytes.HasPrefix(b, utf8BOM) {
		return string(b[len(utf8BOM):]), true
	}
	return string(b), false
}

func fsJoinBOM(text string, bom bool) []byte {
	if bom {
		return append(append([]byte{}, utf8BOM...), text...)
	}
	return []byte(text)
}

// fsWriteFile writes data, creating missing parent folders. An existing
// file keeps its permission bits.
func fsWriteFile(abs string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return os.WriteFile(abs, data, 0o644)
}

// ---- gitignore-aware walk ----

type walkEntry struct {
	Abs   string
	Rel   string // slash-separated, relative to the walk root
	IsDir bool
	Depth int // 1 for direct children of the root
}

type walkOptions struct {
	// Hidden includes names starting with "." (".git" is always skipped).
	Hidden bool
	// MaxDepth limits descent; 0 means unlimited.
	MaxDepth int
	// Dirs also reports directories (files are always reported).
	Dirs bool
}

var errWalkStop = errors.New("stop walk")

// ignoreFiles are read in each folder, in order, with later files winning.
var ignoreFiles = []string{".gitignore", ".ignore"}

// walkTree visits entries under root in sorted order, skipping paths matched
// by .gitignore and .ignore files (from the enclosing repository root down),
// .git/info/exclude and, unless opt.Hidden, hidden names. Symbolic links are
// not followed or reported. fn returns true to stop the walk.
func walkTree(ctx context.Context, root string, opt walkOptions, fn func(walkEntry) bool) error {
	repo := findRepoRoot(root)
	var patterns []gitignore.Pattern
	patterns = append(patterns, readIgnore(filepath.Join(repo, ".git", "info", "exclude"), nil)...)

	// Ignore files of the folders between the repository root and root.
	relRoot, _ := filepath.Rel(repo, root)
	var domain []string
	if relRoot != "." {
		domain = strings.Split(filepath.ToSlash(relRoot), "/")
	}
	dir := repo
	patterns = append(patterns, readIgnoreDir(dir, nil)...)
	for i := range domain {
		dir = filepath.Join(dir, domain[i])
		patterns = append(patterns, readIgnoreDir(dir, domain[:i+1])...)
	}

	w := &walker{ctx: ctx, opt: opt, fn: fn}
	err := w.dir(root, "", domain, patterns, 1)
	if errors.Is(err, errWalkStop) {
		return nil
	}
	return err
}

type walker struct {
	ctx context.Context
	opt walkOptions
	fn  func(walkEntry) bool
}

func (w *walker) dir(abs, rel string, domain []string, patterns []gitignore.Pattern, depth int) error {
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil // unreadable folders are skipped
	}
	matcher := gitignore.NewMatcher(patterns)
	for _, e := range entries {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		name := e.Name()
		if e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		isDir := e.IsDir()
		if name == ".git" && isDir {
			continue
		}
		if !w.opt.Hidden && strings.HasPrefix(name, ".") {
			continue
		}
		if !isDir && !e.Type().IsRegular() {
			continue
		}
		parts := append(append([]string{}, domain...), name)
		if matcher.Match(parts, isDir) {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		childAbs := filepath.Join(abs, name)
		if !isDir {
			if w.fn(walkEntry{Abs: childAbs, Rel: childRel, Depth: depth}) {
				return errWalkStop
			}
			continue
		}
		if w.opt.Dirs && w.fn(walkEntry{Abs: childAbs, Rel: childRel, IsDir: true, Depth: depth}) {
			return errWalkStop
		}
		if w.opt.MaxDepth > 0 && depth >= w.opt.MaxDepth {
			continue
		}
		childPatterns := patterns
		if extra := readIgnoreDir(childAbs, parts); len(extra) > 0 {
			childPatterns = append(append([]gitignore.Pattern{}, patterns...), extra...)
		}
		if err := w.dir(childAbs, childRel, parts, childPatterns, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func findRepoRoot(start string) string {
	cur := start
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return start
		}
		cur = parent
	}
}

func readIgnoreDir(dir string, domain []string) []gitignore.Pattern {
	var out []gitignore.Pattern
	for _, name := range ignoreFiles {
		out = append(out, readIgnore(filepath.Join(dir, name), domain)...)
	}
	return out
}

func readIgnore(path string, domain []string) []gitignore.Pattern {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []gitignore.Pattern
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, gitignore.ParsePattern(line, domain))
	}
	return out
}

// globMatch matches a slash-separated relative path against a glob. A glob
// without "/" matches the base name at any depth, as ripgrep's --glob does.
func globMatch(pattern, rel string) bool {
	pattern = filepath.ToSlash(pattern)
	if !strings.Contains(strings.TrimSuffix(pattern, "/"), "/") {
		ok, _ := doublestar.Match(pattern, rel[strings.LastIndex(rel, "/")+1:])
		return ok
	}
	ok, _ := doublestar.Match(strings.TrimPrefix(pattern, "/"), rel)
	return ok
}

// searchStat classifies the search path. The error text matches the reference.
func searchStat(abs, display string) (isDir bool, err error) {
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("Search path does not exist: %s", display)
		}
		return false, fmt.Errorf("Unable to access %s: %v", display, err)
	}
	return info.IsDir(), nil
}

func searchContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, defaultSearchTimeout)
}

// searchTimeoutError converts a search deadline into the reference error text.
// A cancelled parent context is returned unchanged.
func searchTimeoutError(parent context.Context, err error) error {
	if err == nil {
		return nil
	}
	if parent.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("Search timed out after %d seconds. Consider using a more specific path or pattern.", int(defaultSearchTimeout/time.Second))
	}
	return err
}
