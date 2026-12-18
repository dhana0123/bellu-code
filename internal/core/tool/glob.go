package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

type globTool struct{ paths *Paths }

// NewGlob returns the tool that finds files by glob pattern.
func NewGlob(p *Paths) Tool { return &globTool{paths: p} }

type globInput struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Hidden  bool   `json:"hidden"`
	Limit   *int   `json:"limit"`
}

func (*globTool) Name() string { return "glob" }

func (*globTool) Description() string {
	return `Search file paths using a glob pattern (examples: "**/*.ts", "src/**/*.tsx").`
}

func (*globTool) InputSchema() *jsonschema.Schema {
	return fsObject(map[string]*jsonschema.Schema{
		"pattern": fsString("Glob pattern to match files against"),
		"path":    fsString("Directory to search. Defaults to the current working directory."),
		"hidden":  fsBool("Include hidden files and directories (default: false)."),
		"limit":   fsInt(fmt.Sprintf("Maximum number of matching files to return (default: %d)", defaultSearchLimit)),
	}, "pattern")
}

func (t *globTool) Target(input json.RawMessage) (Target, error) {
	var in globInput
	if err := fsDecode(input, &in); err != nil {
		return Target{}, err
	}
	return fsPathTarget(t.paths, searchPathOrDot(in.Path))
}

func searchPathOrDot(p string) string {
	if p = fsOptionalPath(p); p != "" {
		return p
	}
	return "."
}

func searchLimit(l *int) int {
	if l == nil || *l <= 0 {
		return defaultSearchLimit
	}
	return *l
}

func (t *globTool) Run(ctx context.Context, call Call) (Result, error) {
	var in globInput
	if err := fsDecode(call.Input, &in); err != nil {
		return ErrorResult("%v", err), nil
	}
	if strings.TrimSpace(in.Pattern) == "" {
		return ErrorResult("pattern must not be empty"), nil
	}
	display := searchPathOrDot(in.Path)
	abs, _, err := t.paths.Resolve(display)
	if err != nil {
		return ErrorResult("Unable to find files matching %s: %v", in.Pattern, err), nil
	}
	isDir, err := searchStat(abs, display)
	if err != nil {
		return ErrorResult("%v", err), nil
	}
	if !isDir {
		return ErrorResult("Search path is not a directory: %s", display), nil
	}

	limit := searchLimit(in.Limit)
	sctx, cancel := searchContext(ctx)
	defer cancel()
	var found []string
	truncated := false
	err = walkTree(sctx, abs, walkOptions{Hidden: in.Hidden}, func(e walkEntry) bool {
		if !globMatch(in.Pattern, e.Rel) {
			return false
		}
		if len(found) >= limit {
			truncated = true
			return true
		}
		found = append(found, e.Abs)
		return false
	})
	if err != nil {
		if perr := ctx.Err(); perr != nil {
			return Result{}, perr
		}
		return ErrorResult("%v", searchTimeoutError(ctx, err)), nil
	}

	lines := found
	if len(found) == 0 {
		lines = []string{"No files found"}
	}
	text := strings.Join(lines, "\n")
	if truncated {
		text += fmt.Sprintf("\n\n(Results are truncated: showing first %d results. Consider using a more specific path or pattern.)", len(found))
	}
	return Result{Text: text, Metadata: map[string]any{"count": len(found), "truncated": truncated}}, nil
}

// WithPaths returns the tool working in the folder of p.
func (*globTool) WithPaths(p *Paths) Tool { return &globTool{paths: p} }
