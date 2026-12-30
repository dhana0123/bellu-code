package panels

import "fmt"

// ScrollbackMax is the number of lines that scroll off the top of the main
// screen and stay available (Requirement 21.18).
const ScrollbackMax = 2000

// scrollback keeps the newest max lines, oldest first.
type scrollback struct {
	lines [][]cell
	max   int
}

func (b *scrollback) len() int { return len(b.lines) }

// push stores a copy of row as the newest line and drops the oldest line when
// more than max are kept.
func (b *scrollback) push(row []cell) {
	if b.max <= 0 {
		return
	}
	b.lines = append(b.lines, append([]cell(nil), row...))
	if over := len(b.lines) - b.max; over > 0 {
		// Copy down rather than reslice, so the dropped rows can be freed.
		n := copy(b.lines, b.lines[over:])
		clear(b.lines[n:])
		b.lines = b.lines[:n]
	}
}

// viewRow returns row i (0 = top) of the view: the grid when the view is at the
// bottom, otherwise the window of the scrollback and the grid that ends off
// lines above the bottom. The alternate screen has no scrollback.
func (s *screen) viewRow(i int) []cell {
	off := s.off
	if s.alt || off > s.back.len() {
		off = 0
	}
	if off == 0 {
		return s.grid[i]
	}
	idx := s.back.len() - off + i // index into scrollback followed by grid
	if idx < s.back.len() {
		return padCells(s.back.lines[idx], s.cols)
	}
	return s.grid[idx-s.back.len()]
}

func padCells(r []cell, cols int) []cell {
	if len(r) == cols {
		return r
	}
	out := blankRow(cols)
	copy(out, r)
	return out
}

// ScrollView moves the view by lines (positive goes up into older lines) and
// clamps it to the scrollback. It does nothing on the alternate screen.
func (s *screen) ScrollView(lines int) {
	if s.alt {
		return
	}
	s.off = clamp(s.off+lines, 0, s.back.len())
}

// ViewToBottom returns the view to the live screen.
func (s *screen) ViewToBottom() { s.off = 0 }

// Scrolled reports whether the view is above the bottom.
func (s *screen) Scrolled() bool { return !s.alt && s.off > 0 }

// ScrollbackLen is the number of lines kept in the scrollback.
func (s *screen) ScrollbackLen() int { return s.back.len() }

// ScrollIndicator is the text shown while the view is not at the bottom, "" at
// the bottom: "scrollback N/M" with N lines above the bottom of M kept.
func (s *screen) ScrollIndicator() string {
	if !s.Scrolled() {
		return ""
	}
	return fmt.Sprintf("scrollback %d/%d", s.off, s.back.len())
}
