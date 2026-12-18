package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

const defaultListDepth = 2

type listTool struct{ paths *Paths }

// NewList returns the tool that lists a folder as a tree of paths, honoring
// .gitignore files.
func NewList(p *Paths) Tool { return &listTool{paths: p} }

type listInput struct {
	Path   string `json:"path"`
	Depth  *int   `json:"depth"`
	Hidden bool   `json:"hidden"`
	Limit  *int   `json:"limit"`
}

func (*listTool) Name() string { return "list" }

func (*listTool) Description() string {
	return "List the files and folders under a directory, recursively down to a depth, as one path per line relative to that directory. Folders end with a slash. Files ignored by .gitignore are skipped. Use glob or grep to search, and read to open a file."
}

func (*listTool) InputSchema() *jsonschema.Schema {
	return fsObject(map[string]*jsonschema.Schema{
		"path":   fsString("Directory to list. Defaults to the current working directory."),
		"depth":  fsInt(fmt.Sprintf("How many folder levels to descend (default: %d, 1 lists only direct children).", defaultListDepth)),
		"hidden": fsBool("Include hidden files and directories (default: false)."),
		"limit":  fsInt(fmt.Sprintf("Maximum number of entries to return (default: %d)", defaultSearchLimit)),
	})
}

func (t *listTool) Target(input json.RawMessage) (Target, error) {
	var in listInput
	if err := fsDecode(input, &in); err != nil {
		return Target{}, err
	}
	return fsPathTarget(t.paths, searchPathOrDot(in.Path))
}

func (t *listTool) Run(ctx context.Context, call Call) (Result, error) {
	var in listInput
	if err := fsDecode(call.Input, &in); err != nil {
		return ErrorResult("%v", err), nil
	}
	display := searchPathOrDot(in.Path)
	abs, _, err := t.paths.Resolve(display)
	if err != nil {
		return ErrorResult("Unable to list %s: %v", display, err), nil
	}
	isDir, err := searchStat(abs, display)
	if err != nil {
		return ErrorResult("%v", err), nil
	}
	if !isDir {
		return ErrorResult("Search path is not a directory: %s", display), nil
	}
	depth := defaultListDepth
	if in.Depth != nil && *in.Depth > 0 {
		depth = *in.Depth
	}
	limit := searchLimit(in.Limit)

	sctx, cancel := searchContext(ctx)
	defer cancel()
	var items []string
	truncated := false
	err = walkTree(sctx, abs, walkOptions{Hidden: in.Hidden, MaxDepth: depth, Dirs: true}, func(e walkEntry) bool {
		if len(items) >= limit {
			truncated = true
			return true
		}
		name := e.Rel
		if e.IsDir {
			name += "/"
		}
		items = append(items, name)
		return false
	})
	if err != nil {
		if perr := ctx.Err(); perr != nil {
			return Result{}, perr
		}
		return ErrorResult("%v", searchTimeoutError(ctx, err)), nil
	}

	head := fmt.Sprintf("Listed %s, %d entries", display, len(items))
	if len(items) == 0 {
		return Result{Text: head, Metadata: map[string]any{"count": 0, "truncated": false}}, nil
	}
	text := head + "\n" + strings.Join(items, "\n")
	if truncated {
		text += fmt.Sprintf("\n\n(Results are truncated: showing first %d entries. Consider listing a subfolder or lowering depth.)", len(items))
	}
	return Result{Text: text, Metadata: map[string]any{"count": len(items), "truncated": truncated}}, nil
}

// WithPaths returns the tool working in the folder of p.
func (*listTool) WithPaths(p *Paths) Tool { return &listTool{paths: p} }
