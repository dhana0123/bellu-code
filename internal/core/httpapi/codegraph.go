package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"github.com/dhana0123/bellu-code/internal/codegraph"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// CodeBuildPath is the route that builds the code graph in this process
// (Requirements 14.2, 14.3).
const CodeBuildPath = "/api/experimental/graph/code/build"

// CodeBuildRequest is the body of POST /api/experimental/graph/code/build.
type CodeBuildRequest struct {
	Path string `json:"path,omitempty" jsonschema:"Repository root to build; defaults to the working directory of the server"`
}

// CodeBuildFunc runs one in-process code-graph build of the checkout at root
// and publishes the codegraph.build event. The serve command supplies it over
// the Bellu_Graph engine; it returns the report together with any error.
type CodeBuildFunc func(ctx context.Context, root string) (codegraph.BuildReport, error)

func init() {
	declare(contract.Op{ID: "codegraph.build", Method: "POST", Path: CodeBuildPath,
		Request:  CodeBuildRequest{},
		Response: map[int]any{200: codegraph.BuildReport{}},
		Errors:   []int{400, 503}})
}

// codegraphBuild builds the code graph of a checkout. A build that ends in
// the failed status still answers 200 with its report, whose status and cause
// say what happened; nothing was applied to the graph then (Requirement 14.13).
func (c *Core) codegraphBuild(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[CodeBuildRequest](r)
	if err != nil {
		return err
	}
	if c.d.CodeBuild == nil {
		return ErrUnavailable
	}
	root := req.Path
	if root == "" {
		root = c.d.ProjectDir
	}
	if root == "" {
		return invalid("path", "required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return invalid("path", "invalid_path")
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return invalid("path", "not_a_directory")
	}
	rep, berr := c.d.CodeBuild(r.Context(), abs)
	if rep.Status == "" {
		// The build never produced a report: report it as a failed one.
		rep.Status = codegraph.StatusFailed
		if berr != nil {
			rep.Cause = berr.Error()
		}
	}
	return ok(w, http.StatusOK, rep)
}
