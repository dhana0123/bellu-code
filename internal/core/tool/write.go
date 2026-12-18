package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/jsonschema-go/jsonschema"
)

type writeTool struct{ paths *Paths }

// NewWrite returns the tool that creates or overwrites a file.
func NewWrite(p *Paths) Tool { return &writeTool{paths: p} }

type writeInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (*writeTool) Name() string { return "write" }

func (*writeTool) Description() string {
	return "Writes a file to the local filesystem, overwriting if one exists.\n\nMissing parent directories are created automatically.\n\nUse this tool to create new files or overwrite existing files. For partial changes, use the edit tool instead."
}

func (*writeTool) InputSchema() *jsonschema.Schema {
	return fsObject(map[string]*jsonschema.Schema{
		"path":    fsString("Path to the file to write to"),
		"content": fsString("Content to write to the file"),
	}, "path", "content")
}

func (t *writeTool) Target(input json.RawMessage) (Target, error) {
	var in writeInput
	if err := fsDecode(input, &in); err != nil {
		return Target{}, err
	}
	return fsPathTarget(t.paths, in.Path)
}

func (t *writeTool) Run(ctx context.Context, call Call) (Result, error) {
	var in writeInput
	if err := fsDecode(call.Input, &in); err != nil {
		return ErrorResult("%v", err), nil
	}
	abs, _, err := t.paths.Resolve(in.Path)
	if err != nil {
		return ErrorResult("Unable to write %s: %v", in.Path, err), nil
	}
	defer fsLock(abs)()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	existed := false
	if info, err := os.Stat(abs); err == nil {
		if info.IsDir() {
			return ErrorResult("Unable to write %s: path is a directory", in.Path), nil
		}
		existed = true
	}
	if err := fsWriteFile(abs, []byte(in.Content)); err != nil {
		return ErrorResult("Unable to write %s: %v", in.Path, err), nil
	}
	verb := "Created"
	if existed {
		verb = "Wrote"
	}
	res := fsDisplay(t.paths, abs)
	return Result{
		Text:     fmt.Sprintf("%s file successfully: %s", verb, res),
		Metadata: map[string]any{"existed": existed, "path": filepath.ToSlash(abs)},
	}, nil
}

// WithPaths returns the tool working in the folder of p.
func (*writeTool) WithPaths(p *Paths) Tool { return &writeTool{paths: p} }
