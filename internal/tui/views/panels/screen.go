package panels

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// screen is the terminal model behind the terminal panel (Requirements 21.17
// to 21.20). It keeps a grid of cells that carry the colors and attributes in
// force when they were written (screen_sgr.go), a scrollback of the lines that
// left the top of the main screen (scrollback.go), and an alternate screen with
// scroll regions and line and character insert and delete (screen_alt.go).
// The parser handles printable text, the C0 controls a shell uses, and these
// escape sequences: CSI cursor moves (A B C D E F G H f d e a `), erase (J K
// X), insert and delete (L M @ P), scroll (S T), scroll region (r), SGR (m),
// save and restore cursor, the private modes ?7, ?25, ?47, ?1047 and ?1049,
// and OSC titles. It drops every other sequence without showing it.
type screen struct {
	cols, rows int
	grid       [][]cell // the screen being shown: the main or the alternate grid
	r, c       int      // cursor
	sr, sc     int      // saved cursor (ESC 7, CSI s)
	savedPen   pen
	pen        pen
	top, bot   int  // scroll region, both inclusive
	wrap       bool // autowrap (?7)
	curVis     bool // cursor visible (?25)
	title      string

	// Alternate screen. While alt is set, grid is the alternate grid and the
	// main grid, cursor and region wait in the fields below.
	alt              bool
	main             [][]cell
	mainR, mainC     int
	mainTop, mainBot int
	mainPen          pen
	back             scrollback
	off              int // lines the view is scrolled up into the scrollback
	state            int // parser state
	params           []byte
	pending          []byte // incomplete UTF-8 sequence
	oscEsc           bool
	osc              []byte
}

const (
	stGround = iota
	stEsc
	stCSI
	stOSC
	stCharset
)

func newScreen(cols, rows int) *screen {
	s := &screen{wrap: true, curVis: true}
	s.back.max = ScrollbackMax
	s.resize(cols, rows)
	return s
}

func blankRow(n int) []cell {
	r := make([]cell, n)
	for i := range r {
		r[i] = blankCell
	}
	return r
}

func (s *screen) blankRowPen(n int) []cell {
	r := blankRow(n)
	if s.pen.bg.kind != colDefault {
		for i := range r {
			r[i].bg = s.pen.bg
		}
	}
	return r
}

func resizeGrid(g [][]cell, cols, rows int) [][]cell {
	out := make([][]cell, rows)
	for i := range out {
		out[i] = blankRow(cols)
		if i < len(g) {
			copy(out[i], g[i])
		}
	}
	return out
}

// resize changes the grid size and keeps the cells that still fit. The scroll
// region returns to the whole screen.
func (s *screen) resize(cols, rows int) {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if cols == s.cols && rows == s.rows {
		return
	}
	s.grid = resizeGrid(s.grid, cols, rows)
	if s.alt {
		s.main = resizeGrid(s.main, cols, rows)
	}
	s.cols, s.rows = cols, rows
	s.top, s.bot = 0, rows-1
	s.mainTop, s.mainBot = 0, rows-1
	s.r, s.c = min(s.r, rows-1), min(s.c, cols-1)
	s.sr, s.sc = min(s.sr, rows-1), min(s.sc, cols-1)
	s.off = min(s.off, s.back.len())
}

// ---- scrolling ----

// scrollUp moves the lines top..bot up by n and blanks the bottom lines. Lines
// that leave the top of a main screen whose region starts at row 0 enter the
// scrollback.
func (s *screen) scrollUp(top, bot, n int) {
	n = min(n, bot-top+1)
	for i := 0; i < n; i++ {
		if !s.alt && top == 0 {
			s.back.push(s.grid[top])
		}
		copy(s.grid[top:bot], s.grid[top+1:bot+1])
		s.grid[bot] = s.blankRowPen(s.cols)
	}
}

// scrollDown moves the lines top..bot down by n and blanks the top lines.
func (s *screen) scrollDown(top, bot, n int) {
	n = min(n, bot-top+1)
	for i := 0; i < n; i++ {
		copy(s.grid[top+1:bot+1], s.grid[top:bot])
		s.grid[top] = s.blankRowPen(s.cols)
	}
}

// deleteLines removes n lines at the cursor row, inside the scroll region,
// and does not feed the scrollback.
func (s *screen) deleteLines(n int) {
	if s.r < s.top || s.r > s.bot {
		return
	}
	n = min(n, s.bot-s.r+1)
	copy(s.grid[s.r:s.bot+1-n], s.grid[s.r+n:s.bot+1])
	for i := s.bot + 1 - n; i <= s.bot; i++ {
		s.grid[i] = s.blankRowPen(s.cols)
	}
	s.c = 0
}

// insertLines inserts n blank lines at the cursor row, inside the scroll region.
func (s *screen) insertLines(n int) {
	if s.r < s.top || s.r > s.bot {
		return
	}
	s.scrollDown(s.r, s.bot, n)
	s.c = 0
}

func (s *screen) lineFeed() {
	switch {
	case s.r == s.bot:
		s.scrollUp(s.top, s.bot, 1)
	case s.r < s.rows-1:
		s.r++
	}
}

func (s *screen) reverseIndex() {
	switch {
	case s.r == s.top:
		s.scrollDown(s.top, s.bot, 1)
	case s.r > 0:
		s.r--
	}
}

func (s *screen) put(r rune) {
	if s.c >= s.cols {
		if !s.wrap {
			s.c = s.cols - 1
		} else {
			s.c = 0
			s.lineFeed()
		}
	}
	s.grid[s.r][s.c] = cell{ch: r, fg: s.pen.fg, bg: s.pen.bg, at: s.pen.at}
	s.c++
}

// Write feeds output bytes of the shell to the screen.
func (s *screen) Write(b []byte) {
	if len(s.pending) > 0 {
		b = append(s.pending, b...)
		s.pending = nil
	}
	for len(b) > 0 {
		if s.state == stGround && b[0] >= utf8.RuneSelf {
			if !utf8.FullRune(b) {
				s.pending = append([]byte(nil), b...)
				return
			}
			r, n := utf8.DecodeRune(b)
			s.put(r)
			b = b[n:]
			continue
		}
		s.feed(b[0])
		b = b[1:]
	}
}

func (s *screen) feed(ch byte) {
	// ESC starts a new escape sequence wherever it comes, and ends an
	// unfinished one; inside an OSC it may begin the string terminator.
	if ch == 0x1b && (s.state == stEsc || s.state == stCSI || s.state == stCharset) {
		s.state = stEsc
		return
	}
	if s.state == stOSC && s.oscEsc && ch != '\\' {
		s.state, s.oscEsc = stEsc, false
	}
	switch s.state {
	case stEsc:
		s.state = stGround
		switch ch {
		case '[':
			s.state, s.params = stCSI, s.params[:0]
		case ']':
			s.state, s.oscEsc, s.osc = stOSC, false, s.osc[:0]
		case '(', ')', '*', '+':
			s.state = stCharset
		case '7':
			s.sr, s.sc, s.savedPen = s.r, s.c, s.pen
		case '8':
			s.r, s.c, s.pen = min(s.sr, s.rows-1), min(s.sc, s.cols-1), s.savedPen
		case 'D':
			s.lineFeed()
		case 'E':
			s.c = 0
			s.lineFeed()
		case 'M':
			s.reverseIndex()
		case 'c':
			s.reset()
		}
	case stCharset:
		s.state = stGround
	case stOSC:
		switch {
		case ch == 0x07:
			s.endOSC()
		case s.oscEsc && ch == '\\':
			s.endOSC()
		default:
			s.oscEsc = ch == 0x1b
			if !s.oscEsc && len(s.osc) < 256 {
				s.osc = append(s.osc, ch)
			}
		}
	case stCSI:
		if ch >= 0x40 && ch <= 0x7e {
			s.csi(ch)
			s.state = stGround
			return
		}
		s.params = append(s.params, ch)
	default:
		s.control(ch)
	}
}

// endOSC finishes an operating system command; only the window title (0 and 2)
// is kept.
func (s *screen) endOSC() {
	s.state = stGround
	str := string(s.osc)
	for _, p := range []string{"0;", "2;"} {
		if t, ok := strings.CutPrefix(str, p); ok {
			s.title = strings.Map(func(r rune) rune {
				if r < 0x20 || r == 0x7f {
					return -1
				}
				return r
			}, t)
		}
	}
}

func (s *screen) control(ch byte) {
	switch ch {
	case 0x1b:
		s.state = stEsc
	case '\r':
		s.c = 0
	case '\n', 0x0b, 0x0c:
		s.lineFeed()
	case '\b':
		if s.c > 0 {
			s.c--
		}
	case '\t':
		s.c = min((s.c/8+1)*8, s.cols-1)
	default:
		if ch >= 0x20 && ch < 0x7f {
			s.put(rune(ch))
		}
	}
}

// reset is ESC c: the main screen, blank and home, with default attributes.
func (s *screen) reset() {
	if s.alt {
		s.leaveAlt(true)
	}
	s.pen, s.savedPen = pen{}, pen{}
	s.top, s.bot = 0, s.rows-1
	s.wrap, s.curVis = true, true
	s.clearAll()
}

func (s *screen) clearAll() {
	for i := range s.grid {
		s.grid[i] = blankRow(s.cols)
	}
	s.r, s.c = 0, 0
}

// rawParams parses the numeric parameters of a CSI sequence without a private
// marker. Empty parameters are zero; ':' separates like ';'.
func (s *screen) rawParams() []int {
	p := strings.TrimLeft(string(s.params), "?<=>")
	p = strings.ReplaceAll(p, ":", ";")
	var out []int
	for _, f := range strings.Split(p, ";") {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

// nums returns the numeric parameters; def fills missing and zero values.
func (s *screen) nums(def int) []int {
	out := s.rawParams()
	for i, n := range out {
		if n == 0 {
			out[i] = def
		}
	}
	return out
}

func (s *screen) csi(final byte) {
	for _, b := range s.params {
		if b >= 0x20 && b <= 0x2f { // an intermediate byte: a sequence this model does not know
			return
		}
	}
	if len(s.params) > 0 && strings.ContainsRune("<=>", rune(s.params[0])) {
		return
	}
	if len(s.params) > 0 && s.params[0] == '?' {
		s.privateMode(final)
		return
	}
	n := s.nums(1)
	switch final {
	case 'm':
		s.sgrString(string(s.params))
	case 'A':
		s.r = max(s.r-n[0], 0)
	case 'B', 'e':
		s.r = min(s.r+n[0], s.rows-1)
	case 'C', 'a':
		s.c = min(s.c+n[0], s.cols-1)
	case 'D':
		s.c = max(s.c-n[0], 0)
	case 'E':
		s.r, s.c = min(s.r+n[0], s.rows-1), 0
	case 'F':
		s.r, s.c = max(s.r-n[0], 0), 0
	case 'G', '`':
		s.c = clamp(n[0]-1, 0, s.cols-1)
	case 'd':
		s.r = clamp(n[0]-1, 0, s.rows-1)
	case 'H', 'f':
		s.r = clamp(n[0]-1, 0, s.rows-1)
		col := 1
		if len(n) > 1 {
			col = n[1]
		}
		s.c = clamp(col-1, 0, s.cols-1)
	case 'J':
		s.eraseDisplay(s.rawParams()[0])
	case 'K':
		s.eraseLine(s.rawParams()[0])
	case 'X':
		s.eraseChars(n[0])
	case 'L':
		s.insertLines(n[0])
	case 'M':
		s.deleteLines(n[0])
	case '@':
		s.insertChars(n[0])
	case 'P':
		s.deleteChars(n[0])
	case 'S':
		s.scrollUp(s.top, s.bot, n[0])
	case 'T':
		if len(s.params) == 0 || len(n) == 1 {
			s.scrollDown(s.top, s.bot, n[0])
		}
	case 'r':
		s.setRegion(n)
	case 's':
		s.sr, s.sc, s.savedPen = s.r, s.c, s.pen
	case 'u':
		s.r, s.c, s.pen = min(s.sr, s.rows-1), min(s.sc, s.cols-1), s.savedPen
	}
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }

func (s *screen) eraseLine(mode int) {
	row := s.grid[s.r]
	from, to := s.c, s.cols
	switch mode {
	case 1:
		from, to = 0, s.c+1
	case 2:
		from, to = 0, s.cols
	}
	for i := from; i < to && i < s.cols; i++ {
		row[i] = s.blankCellPen()
	}
}

func (s *screen) eraseDisplay(mode int) {
	switch mode {
	case 0:
		s.eraseLine(0)
		for i := s.r + 1; i < s.rows; i++ {
			s.grid[i] = s.blankRowPen(s.cols)
		}
	case 1:
		s.eraseLine(1)
		for i := 0; i < s.r; i++ {
			s.grid[i] = s.blankRowPen(s.cols)
		}
	default: // 2 and 3
		for i := range s.grid {
			s.grid[i] = s.blankRowPen(s.cols)
		}
	}
}

// Lines returns the rows of the view as plain text without trailing spaces.
// When cursor is set, the cursor cell of a view at the bottom is drawn in
// reverse video.
func (s *screen) Lines(cursor bool) []string {
	return s.render(nil, cursor)
}
