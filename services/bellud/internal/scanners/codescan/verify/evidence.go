package verify

import (
	"os"
	"path/filepath"
	"strings"
)

// Failure reasons returned by CheckEvidence.
const (
	ReasonFileMissing     = "file_missing"
	ReasonLineRangeOOB    = "line_range_out_of_bounds"
	ReasonExcerptNotFound = "excerpt_not_found"
	maxEvidenceFileBytes  = 16 << 20
)

func normalizeWS(s string) string { return strings.Join(strings.Fields(s), " ") }

// CheckEvidence applies Deterministic_Evidence: the file exists inside
// repoRoot, 1 <= start <= end <= last line, and the whitespace-normalized
// excerpt is a substring of the whitespace-normalized text of that range.
func CheckEvidence(repoRoot string, ev AssessmentEvidence) (ok bool, failReason string) {
	data, found := readInside(repoRoot, ev.File)
	if !found {
		return false, ReasonFileMissing
	}
	text := strings.TrimSuffix(string(data), "\n")
	lines := strings.Split(text, "\n")
	if len(data) == 0 {
		lines = nil
	}
	if ev.StartLine < 1 || ev.EndLine < ev.StartLine || ev.EndLine > len(lines) {
		return false, ReasonLineRangeOOB
	}
	want := normalizeWS(ev.Excerpt)
	if want == "" || !strings.Contains(normalizeWS(strings.Join(lines[ev.StartLine-1:ev.EndLine], "\n")), want) {
		return false, ReasonExcerptNotFound
	}
	return true, ""
}

// readInside reads rel under root, refusing absolute paths, traversal and
// symlinks that resolve outside root.
func readInside(root, rel string) ([]byte, bool) {
	if rel == "" || filepath.IsAbs(rel) {
		return nil, false
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, false
	}
	p, err := filepath.EvalSymlinks(filepath.Join(realRoot, clean))
	if err != nil {
		return nil, false
	}
	if r, err := filepath.Rel(realRoot, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return nil, false
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxEvidenceFileBytes {
		return nil, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	return b, true
}
