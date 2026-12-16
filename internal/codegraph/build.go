package codegraph

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/graph"
)

// BuildRequest describes one build.
type BuildRequest struct {
	// Root is the repository checkout.
	Root string
	// DataDir holds the Code_Graph_Cache under code-graph/<repo_id>/_cache.
	// Empty disables the cache.
	DataDir string
	// Packages are the manifest dependency names imports may resolve to.
	Packages []string
	// Events receives the codegraph.build event. May be nil.
	Events Publisher
}

// Build walks the checkout, extracts (or loads from the cache) every file,
// resolves references, clusters, and applies one Observation_Batch named
// code/<repo_id>. Unreadable or unparseable files are skipped and listed
// (status success_with_warnings). A walk error, cancellation or Apply error
// returns a failed report and the error; nothing is applied then.
func Build(ctx context.Context, eng graph.Engine, req BuildRequest) (BuildReport, error) {
	rep := BuildReport{Status: StatusFailed}
	fail := func(err error) (BuildReport, error) {
		rep.Status, rep.Cause = StatusFailed, err.Error()
		rep.Entities, rep.Relations, rep.Retired = 0, 0, 0
		rep.publish(req.Events)
		return rep, err
	}
	if eng == nil {
		return fail(errors.New("codegraph: no graph engine"))
	}
	repoID, err := RepoID(req.Root)
	if err != nil {
		return fail(err)
	}
	rep.RepoID = repoID
	root, err := realRoot(req.Root)
	if err != nil {
		return fail(err)
	}
	walked, skipped, err := Walk(ctx, root)
	if err != nil {
		return fail(err)
	}
	rep.Skipped = skipped
	revision, err := Revision(root, walked)
	if err != nil {
		return fail(err)
	}
	rep.Revision = revision

	var cache *Cache
	if req.DataDir != "" {
		cache = NewCache(req.DataDir, repoID)
	}
	var (
		built   []builtFile
		results []FileResult
	)
	for _, f := range walked {
		if err := ctx.Err(); err != nil {
			return fail(fmt.Errorf("codegraph: build cancelled: %w", err))
		}
		lang := DetectLang(f.Path)
		if !lang.Supported() {
			built = append(built, builtFile{File: f})
			continue
		}
		res, ok := cache.Get(f.SHA256, lang, f.Path)
		if !ok {
			src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
			if err != nil {
				rep.Skipped = append(rep.Skipped, SkippedFile{Path: f.Path, Cause: err.Error()})
				continue
			}
			if bytes.IndexByte(src, 0) >= 0 || !utf8.Valid(src) {
				res = FileResult{Path: f.Path, Lang: lang, Errors: []string{"unsupported encoding"}}
			} else {
				res = Extract(lang, f.Path, src)
				res.Lines = countLines(src)
			}
			if cache != nil {
				_ = cache.Put(f.SHA256, lang, res)
			}
		}
		if len(res.Errors) > 0 {
			rep.Skipped = append(rep.Skipped, SkippedFile{Path: f.Path, Cause: res.Errors[0]})
			continue
		}
		built = append(built, builtFile{File: f, Lang: lang, Lines: res.Lines})
		results = append(results, res)
	}
	sortSkipped(rep.Skipped)

	resolution := Resolve(repoID, results, req.Packages)
	rep.Ambiguous = resolution.Ambiguous
	b, err := assembleBatch(repoID, revision, built, resolution)
	if err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(fmt.Errorf("codegraph: build cancelled: %w", err))
	}
	receipt, err := eng.Ingest().Apply(ctx, b)
	if err != nil {
		return fail(fmt.Errorf("codegraph: apply batch: %w", err))
	}
	rep.Entities, rep.Relations, rep.Retired = len(b.Entities), len(b.Relations), receipt.Removed
	rep.Status = StatusSuccess
	if len(rep.Skipped) > 0 {
		rep.Status = StatusSuccessWithWarnings
	}
	rep.publish(req.Events)
	return rep, nil
}

func countLines(src []byte) int {
	if len(src) == 0 {
		return 0
	}
	n := bytes.Count(src, []byte{'\n'})
	if src[len(src)-1] != '\n' {
		n++
	}
	return n
}
