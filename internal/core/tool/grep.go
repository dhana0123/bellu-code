package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

type grepTool struct{ paths *Paths }

// NewGrep returns the tool that searches file contents with a regular
// expression. It uses Go's regexp package over a .gitignore-aware walk.
func NewGrep(p *Paths) Tool { return &grepTool{paths: p} }

type grepInput struct {
	Pattern       string `json:"pattern"`
	Path          string `json:"path"`
	Include       string `json:"include"`
	Literal       bool   `json:"literal"`
	CaseSensitive *bool  `json:"caseSensitive"`
	Limit         *int   `json:"limit"`
}

func (*grepTool) Name() string { return "grep" }

func (*grepTool) Description() string {
	return "Search file contents using a regular expression (Go RE2 syntax) or literal text matching. Use it to locate specific code, symbols, or text patterns, and narrow searches with `path` or `include`. Files ignored by .gitignore are skipped. Returns matching file paths, line numbers, and line previews."
}

func (*grepTool) InputSchema() *jsonschema.Schema {
	one := 1
	pattern := fsString("Regular expression or literal text to match in file contents.")
	pattern.MinLength = &one
	return fsObject(map[string]*jsonschema.Schema{
		"pattern":       pattern,
		"path":          fsString("File or directory to search. Defaults to the current working directory."),
		"include":       fsString(`Glob pattern to filter files (for example, "*.js" or "*.{ts,tsx}")`),
		"literal":       fsBool("Treat `pattern` as exact text instead of a regular expression (default: false)."),
		"caseSensitive": fsBool("Use case-sensitive matching (default: true)."),
		"limit":         fsInt(fmt.Sprintf("Maximum number of matching lines to return (default: %d)", defaultSearchLimit)),
	}, "pattern")
}

func (t *grepTool) Target(input json.RawMessage) (Target, error) {
	var in grepInput
	if err := fsDecode(input, &in); err != nil {
		return Target{}, err
	}
	return fsPathTarget(t.paths, searchPathOrDot(in.Path))
}

type grepMatch struct {
	file string
	line int
	text string
}

func (t *grepTool) Run(ctx context.Context, call Call) (Result, error) {
	var in grepInput
	if err := fsDecode(call.Input, &in); err != nil {
		return ErrorResult("%v", err), nil
	}
	if in.Pattern == "" {
		return ErrorResult("Pattern must not be empty"), nil
	}
	expr := in.Pattern
	if in.Literal {
		expr = regexp.QuoteMeta(expr)
	}
	if in.CaseSensitive != nil && !*in.CaseSensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return ErrorResult("Invalid regex pattern: %v", err), nil
	}

	display := searchPathOrDot(in.Path)
	abs, _, err := t.paths.Resolve(display)
	if err != nil {
		return ErrorResult("Unable to grep for %s: %v", in.Pattern, err), nil
	}
	isDir, err := searchStat(abs, display)
	if err != nil {
		return ErrorResult("%v", err), nil
	}

	limit := searchLimit(in.Limit)
	sctx, cancel := searchContext(ctx)
	defer cancel()

	var matches []grepMatch
	truncated := false
	// scan returns true when the limit is exceeded.
	scan := func(file string) bool {
		return scanFile(sctx, file, re, func(line int, text string) bool {
			if len(matches) >= limit {
				truncated = true
				return true
			}
			matches = append(matches, grepMatch{file, line, text})
			return false
		})
	}
	if isDir {
		err = walkTree(sctx, abs, walkOptions{Hidden: true}, func(e walkEntry) bool {
			if in.Include != "" && !globMatch(in.Include, e.Rel) {
				return false
			}
			return scan(e.Abs)
		})
	} else {
		scan(abs)
		err = sctx.Err()
	}
	if err == nil {
		err = sctx.Err()
	}
	if err != nil {
		if perr := ctx.Err(); perr != nil {
			return Result{}, perr
		}
		return ErrorResult("%v", searchTimeoutError(ctx, err)), nil
	}

	var lines []string
	if len(matches) == 0 {
		lines = []string{"No matches found"}
	} else {
		lines = []string{fmt.Sprintf("Found %d matches", len(matches))}
	}
	current := ""
	for _, m := range matches {
		if current != m.file {
			if current != "" {
				lines = append(lines, "")
			}
			current = m.file
			lines = append(lines, filepath.ToSlash(m.file)+":")
		}
		lines = append(lines, fmt.Sprintf("  Line %d: %s", m.line, m.text))
	}
	if truncated {
		lines = append(lines, "", fmt.Sprintf("(Results are truncated: showing first %d results. Consider using a more specific path or pattern.)", len(matches)))
	}
	return Result{Text: strings.Join(lines, "\n"), Metadata: map[string]any{"matches": len(matches), "truncated": truncated}}, nil
}

// scanFile reports each matching line to emit, which returns true to stop.
// Files with a NUL byte in their first block are skipped as binary. It
// returns true when emit asked to stop.
func scanFile(ctx context.Context, path string, re *regexp.Regexp, emit func(line int, text string) bool) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	if head, _ := r.Peek(8 * 1024); bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	for n := 1; ; n++ {
		if n%1024 == 0 && ctx.Err() != nil {
			return false
		}
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			if bytes.IndexByte(line, 0) >= 0 {
				return false
			}
			text := strings.TrimRight(string(line), "\r\n")
			if re.MatchString(text) {
				if len(text) > maxLineChars {
					text = fsTruncateUTF8(text, maxLineChars) + "..."
				}
				if emit(n, text) {
					return true
				}
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return false
			}
			return false
		}
	}
}

func fsTruncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// WithPaths returns the tool working in the folder of p.
func (*grepTool) WithPaths(p *Paths) Tool { return &grepTool{paths: p} }
