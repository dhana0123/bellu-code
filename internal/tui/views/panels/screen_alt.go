package panels

import "strings"

// The alternate screen and the editing sequences that full-screen programs use
// (Requirement 21.20): absolute cursor addressing is in screen.go, this file
// has the screen switch, the scroll region and the insert, delete and erase of
// characters.

// privateMode handles CSI ? Pm h and CSI ? Pm l.
func (s *screen) privateMode(final byte) {
	if final != 'h' && final != 'l' {
		return
	}
	on := final == 'h'
	for _, f := range strings.Split(string(s.params[1:]), ";") {
		switch f {
		case "7":
			s.wrap = on
		case "25":
			s.curVis = on
		case "47", "1047":
			if on {
				s.enterAlt(false)
			} else {
				s.leaveAlt(false)
			}
		case "1049":
			if on {
				s.enterAlt(true)
			} else {
				s.leaveAlt(true)
			}
		}
	}
}

// enterAlt switches to a blank alternate screen. The main grid, its scrollback,
// its cursor and its scroll region wait until leaveAlt.
func (s *screen) enterAlt(_ bool) {
	if s.alt {
		return
	}
	s.main, s.alt = s.grid, true
	s.mainR, s.mainC, s.mainPen = s.r, s.c, s.pen
	s.mainTop, s.mainBot = s.top, s.bot
	s.grid = resizeGrid(nil, s.cols, s.rows)
	s.top, s.bot = 0, s.rows-1
	s.off = 0
}

// leaveAlt returns to the main screen and its scrollback. With restore the
// cursor goes back to where enterAlt found it.
func (s *screen) leaveAlt(restore bool) {
	if !s.alt {
		return
	}
	s.grid, s.main, s.alt = s.main, nil, false
	s.top, s.bot = s.mainTop, s.mainBot
	s.pen = s.mainPen
	if restore {
		s.r, s.c = min(s.mainR, s.rows-1), min(s.mainC, s.cols-1)
	}
	s.r, s.c = min(s.r, s.rows-1), min(s.c, s.cols-1)
}

// Alt reports whether a program shows the alternate screen.
func (s *screen) Alt() bool { return s.alt }

// setRegion handles CSI t ; b r. An invalid region leaves the old one. The
// cursor goes home.
func (s *screen) setRegion(n []int) {
	t, b := 1, s.rows
	if len(n) > 0 {
		t = n[0]
	}
	if len(n) > 1 {
		b = n[1]
	}
	t, b = clamp(t-1, 0, s.rows-1), clamp(b-1, 0, s.rows-1)
	if t >= b {
		return
	}
	s.top, s.bot = t, b
	s.r, s.c = 0, 0
}

// insertChars is ICH: n blanks at the cursor, the rest of the row shifts right.
func (s *screen) insertChars(n int) {
	row := s.grid[s.r]
	c := min(s.c, s.cols-1)
	n = min(n, s.cols-c)
	copy(row[c+n:], row[c:s.cols-n])
	for i := c; i < c+n; i++ {
		row[i] = s.blankCellPen()
	}
}

// deleteChars is DCH: n cells at the cursor go, the rest of the row shifts left.
func (s *screen) deleteChars(n int) {
	row := s.grid[s.r]
	c := min(s.c, s.cols-1)
	n = min(n, s.cols-c)
	copy(row[c:], row[c+n:])
	for i := s.cols - n; i < s.cols; i++ {
		row[i] = s.blankCellPen()
	}
}

// eraseChars is ECH: n cells at the cursor become blank, nothing shifts.
func (s *screen) eraseChars(n int) {
	row := s.grid[s.r]
	for i := min(s.c, s.cols-1); i < min(s.c+n, s.cols); i++ {
		row[i] = s.blankCellPen()
	}
}
