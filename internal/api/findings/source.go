package findings

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
)

const (
	defaultContext = 5
	maxContext     = 50
	maxWindowLines = 200
	maxSourceBytes = 1 << 20
	binarySniff    = 8 << 10
)

// RootLister lists the scan roots; scans.RootService satisfies it.
type RootLister interface{ List() []belluscan.Root }

// SourceWindow is the code around a finding (Requirement 17.1, 17.4).
type SourceWindow struct {
	Path      string   `json:"path"`
	FirstLine int      `json:"firstLine"`
	StartLine int      `json:"startLine"`
	EndLine   int      `json:"endLine"`
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated"`
}

var (
	errOutsideRoot = errors.New("path is outside the scan root")
	errUnreadable  = errors.New("file cannot be read")
)

// MountSource registers GET /api/experimental/findings/{id}/source. With the
// flag off or no store it answers 404. `full=1` returns the whole file (up to
// 1 MiB) instead of the window around the finding; startLine and endLine still
// mark the finding's lines.
func MountSource(mux Registrar, store *findings.Store, roots RootLister, enabled bool) {
	pattern := "GET " + Prefix + "/{id}/source"
	if !enabled || store == nil {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { notFound(w, "findings are not enabled") })
		return
	}
	h := &sourceHandler{store: store, roots: roots}
	mux.HandleFunc(pattern, h.get)
}

type sourceHandler struct {
	store *findings.Store
	roots RootLister
}

func (h *sourceHandler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	ctxLines := defaultContext
	if v := r.URL.Query().Get("context"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > maxContext {
			invalid(w, "context", "must be an integer from 0 to 50")
			return
		}
		ctxLines = n
	}
	full := false
	if v := r.URL.Query().Get("full"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			invalid(w, "full", "must be true or false")
			return
		}
		full = b
	}
	f, _, err := h.store.Get(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	ref, start, end := sourceLocation(f)
	if ref == "" {
		notFound(w, "finding has no file location")
		return
	}
	root, ok := h.rootFor(f.AssetID)
	if !ok {
		notFound(w, "no scan root for the finding's asset")
		return
	}
	abs, err := resolveSource(root, ref)
	switch {
	case errors.Is(err, errOutsideRoot):
		writeJSON(w, http.StatusForbidden, map[string]string{"_tag": "ForbiddenError", "message": "path is outside the scan root"})
		return
	case err != nil:
		notFound(w, "file could not be read")
		return
	}
	lines, cut, err := readLines(abs)
	if err != nil {
		notFound(w, "file could not be read")
		return
	}
	n := len(lines)
	if start < 1 {
		start = 1
	}
	if end < start {
		end = start
	}
	if n > 0 {
		start, end = min(start, n), min(end, n)
	}
	var win SourceWindow
	if full {
		win = SourceWindow{FirstLine: 1, StartLine: start, EndLine: end, Lines: lines, Truncated: cut}
	} else {
		win = window(lines, start, end, ctxLines)
	}
	win.Path = ref
	writeJSON(w, http.StatusOK, win)
}

// rootFor returns the scan root whose target id is assetID.
func (h *sourceHandler) rootFor(assetID string) (string, bool) {
	if h.roots == nil || assetID == "" {
		return "", false
	}
	for _, r := range h.roots.List() {
		if id, err := belluscan.TargetID(r.Path); err == nil && id == assetID {
			return r.Path, true
		}
	}
	return "", false
}

// sourceLocation is the file of a finding: details.path, else the first file
// evidence. start comes from the evidence line, end from details.end_line.
func sourceLocation(f findings.Finding) (ref string, start, end int) {
	var d struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
	}
	if len(f.Details) > 0 {
		_ = json.Unmarshal(f.Details, &d)
	}
	var ev *findings.EvidenceRef
	for i := range f.Evidence {
		if f.Evidence[i].Kind == "file" {
			ev = &f.Evidence[i]
			break
		}
	}
	ref = d.Path
	if ref == "" && ev != nil {
		ref = ev.Ref
	}
	start = d.StartLine
	if start == 0 && ev != nil && (d.Path == "" || ev.Ref == d.Path) {
		start = ev.Line
	}
	return ref, start, d.EndLine
}

// resolveSource joins ref to rootPath and returns the file's absolute path
// with symbolic links resolved. It answers errOutsideRoot when the result
// lies outside the resolved root and errUnreadable for anything else.
func resolveSource(rootPath, ref string) (string, error) {
	if rootPath == "" || ref == "" || strings.ContainsRune(ref, 0) {
		return "", errUnreadable
	}
	root, err := filepath.Abs(rootPath)
	if err != nil {
		return "", errUnreadable
	}
	evalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", errUnreadable
	}
	abs := ref
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	abs = filepath.Clean(abs)
	if !within(root, abs) && !within(evalRoot, abs) {
		return "", errOutsideRoot
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errUnreadable
	}
	if !within(evalRoot, real) {
		return "", errOutsideRoot
	}
	return real, nil
}

// within reports whether p is root or lies below it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// readLines reads up to 1 MiB of a regular text file and splits it into lines.
// cut reports that the file is larger and only its first 1 MiB was read.
func readLines(path string) (lines []string, cut bool, err error) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, false, errUnreadable
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, errUnreadable
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSourceBytes))
	if err != nil {
		return nil, false, errUnreadable
	}
	if bytes.IndexByte(data[:min(len(data), binarySniff)], 0) >= 0 {
		return nil, false, errUnreadable
	}
	cut = fi.Size() > maxSourceBytes
	if cut {
		// Drop the partial last line.
		if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
			data = data[:i]
		}
	}
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return []string{}, cut, nil
	}
	lines = strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines, cut, nil
}

// window returns lines [max(1,start-context), min(len,end+context)] (1-based),
// capped at 200 lines. start and end are the finding's own lines.
func window(lines []string, start, end, context int) SourceWindow {
	first := max(1, start-context)
	last := min(len(lines), end+context)
	out := SourceWindow{FirstLine: first, StartLine: start, EndLine: end, Lines: []string{}}
	if last < first {
		return out
	}
	if last-first+1 > maxWindowLines {
		last = first + maxWindowLines - 1
		out.Truncated = true
	}
	out.Lines = append(out.Lines, lines[first-1:last]...)
	return out
}
