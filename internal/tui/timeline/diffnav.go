package timeline

import (
	"crypto/sha256"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Hunks returns the row index of every hunk header of a unified diff patch,
// in order. The index counts the rows of the unified layout (ParseDiff), one
// row per diff line.
func Hunks(patch string) []int { return HunkRows(patch, false) }

// HunkRows returns the row index of every hunk header as the rows of
// RenderDiffMode lay them out. A hunk header takes one row in both layouts, but
// the split layout pairs deletions with additions, so the rows after a change
// block differ.
func HunkRows(patch string, split bool) []int {
	var out []int
	row := 0
	lines := ParseDiff(patch)
	for i := 0; i < len(lines); {
		switch lines[i].Kind {
		case DiffHunk:
			out = append(out, row)
			row++
			i++
		case DiffContext:
			row++
			i++
		default:
			if !split {
				row++
				i++
				continue
			}
			dels, adds := 0, 0
			for i < len(lines) && lines[i].Kind == DiffDelete {
				dels++
				i++
			}
			for i < len(lines) && lines[i].Kind == DiffAdd {
				adds++
				i++
			}
			row += max(dels, adds)
		}
	}
	return out
}

// NextHunk returns the hunk start after pos for dir > 0 and the one before pos
// for dir < 0. hunks must be ascending. When no hunk lies in that direction, or
// dir is 0, it returns pos unchanged.
func NextHunk(pos int, hunks []int, dir int) int {
	switch {
	case dir > 0:
		for _, h := range hunks {
			if h > pos {
				return h
			}
		}
	case dir < 0:
		for i := len(hunks) - 1; i >= 0; i-- {
			if hunks[i] < pos {
				return hunks[i]
			}
		}
	}
	return pos
}

// NextFile moves a file selection by one in direction dir over n files. At an
// end, or when n is 0, it returns pos unchanged.
func NextFile(pos, n, dir int) int {
	switch {
	case dir > 0 && pos+1 < n:
		return pos + 1
	case dir < 0 && pos-1 >= 0 && pos-1 < n:
		return pos - 1
	}
	return pos
}

// RenderDiffMode renders a unified diff patch as lines no wider than width in
// the unified or the split layout, whatever the width is. RenderDiff chooses
// the layout from the width alone.
func RenderDiffMode(patch string, width int, split bool, p theme.Profile) []string {
	rows, _ := RenderDiffRows(patch, width, split, false, p)
	return rows
}

// RenderDiffRows is RenderDiffMode with the diff_wrap preference. It also
// returns the row index of every hunk header, which wrapped lines move.
func RenderDiffRows(patch string, width int, split, wrap bool, p theme.Profile) (rows []string, hunks []int) {
	if width < 1 {
		return nil, nil
	}
	return layoutDiff(ParseDiff(patch), width, split, wrap, p)
}

// ---- Review_Marks ----

// ReviewKey identifies a file in one source of one session.
type ReviewKey struct{ Session, Source, Path string }

// ReviewMarks records which files the user has reviewed. A mark holds the
// SHA-256 of the diff text of the file when it was set, so a file whose diff
// changed has no mark: Marked compares on every read and drops a stale mark.
type ReviewMarks struct {
	mu sync.Mutex
	m  map[ReviewKey][sha256.Size]byte
}

// NewReviewMarks returns an empty set.
func NewReviewMarks() *ReviewMarks { return &ReviewMarks{m: map[ReviewKey][sha256.Size]byte{}} }

// Marks is the set the Diff_Viewer uses. It lives as long as the process.
var Marks = NewReviewMarks()

// Marked reports whether the file has a mark that matches its current diff
// text. A mark of an older text is removed.
func (r *ReviewMarks) Marked(k ReviewKey, diffText string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.marked(k, diffText)
}

func (r *ReviewMarks) marked(k ReviewKey, diffText string) bool {
	h, ok := r.m[k]
	if !ok {
		return false
	}
	if h != sha256.Sum256([]byte(diffText)) {
		delete(r.m, k)
		return false
	}
	return true
}

// Toggle flips the mark of the file and returns whether it is marked now.
func (r *ReviewMarks) Toggle(k ReviewKey, diffText string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.marked(k, diffText) {
		delete(r.m, k)
		return false
	}
	r.m[k] = sha256.Sum256([]byte(diffText))
	return true
}

// ReviewFile is a file of a diff source as the marks see it.
type ReviewFile struct{ Path, Text string }

// Count returns how many of files are marked in the session and source.
func (r *ReviewMarks) Count(session, source string, files []ReviewFile) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, f := range files {
		if r.marked(ReviewKey{session, source, f.Path}, f.Text) {
			n++
		}
	}
	return n
}
