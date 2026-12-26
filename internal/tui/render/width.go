package render

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// Ellipsis is appended by Truncate when text is cut.
const Ellipsis = "…"

// ansiEnd returns the index just past an escape sequence starting at s[i]
// (which must be 0x1b), or i+1 when the sequence is not recognised.
func ansiEnd(s string, i int) int {
	j := i + 1
	if j >= len(s) {
		return j
	}
	switch s[j] {
	case '[': // CSI: parameters then a final byte 0x40-0x7e
		for j++; j < len(s); j++ {
			if s[j] >= 0x40 && s[j] <= 0x7e {
				return j + 1
			}
		}
		return len(s)
	case ']': // OSC: ends with BEL or ST
		for j++; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
		}
		return len(s)
	}
	return j + 1
}

// segment is either an escape sequence (width 0) or a grapheme cluster.
type segment struct {
	text  string
	width int
	esc   bool
}

func segments(s string) []segment {
	var out []segment
	start := 0
	flush := func(end int) {
		g := uniseg.NewGraphemes(s[start:end])
		for g.Next() {
			out = append(out, segment{text: g.Str(), width: clusterWidth(g.Str())})
		}
	}
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			flush(i)
			e := ansiEnd(s, i)
			out = append(out, segment{text: s[i:e], esc: true})
			i, start = e, e
			continue
		}
		i++
	}
	flush(len(s))
	return out
}

func clusterWidth(g string) int {
	if g == "\t" {
		return 1
	}
	if r, _ := utf8.DecodeRuneInString(g); r != utf8.RuneError && (r < 0x20 || r == 0x7f) {
		return 0
	}
	return uniseg.StringWidth(g)
}

// Width returns the display width of s in terminal cells. Wide and emoji
// clusters count 2, combining marks 0, and ANSI escape sequences 0.
func Width(s string) int {
	n := 0
	for _, sg := range segments(s) {
		n += sg.width
	}
	return n
}

// Truncate cuts s to at most max cells, appending an ellipsis when cut.
// Escape sequences are preserved so styles are not left half-open.
func Truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if Width(s) <= max {
		return s
	}
	ew := Width(Ellipsis)
	limit := max - ew
	if limit < 0 {
		return ""
	}
	var b strings.Builder
	w := 0
	for _, sg := range segments(s) {
		if sg.esc {
			b.WriteString(sg.text)
			continue
		}
		if w+sg.width > limit {
			continue // keep scanning only for trailing escapes
		}
		b.WriteString(sg.text)
		w += sg.width
	}
	b.WriteString(Ellipsis)
	return b.String()
}

// Wrap breaks s into lines of at most width cells. Existing newlines are
// kept, words break at spaces, and words longer than width break between
// grapheme clusters. Trailing spaces at a break are dropped.
func Wrap(s string, width int) []string {
	if width <= 0 {
		return []string{""}
	}
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		lines = append(lines, wrapLine(para, width)...)
	}
	return lines
}

func wrapLine(p string, width int) []string {
	var (
		lines []string
		cur   strings.Builder
		curW  int
		word  []segment
		wordW int
		space strings.Builder
		spW   int
	)
	emit := func() {
		lines = append(lines, cur.String())
		cur.Reset()
		curW = 0
	}
	placeWord := func() {
		if len(word) == 0 {
			return
		}
		if curW > 0 && curW+spW+wordW > width {
			emit()
		} else if curW > 0 {
			cur.WriteString(space.String())
			curW += spW
		}
		space.Reset()
		spW = 0
		for _, sg := range word {
			if !sg.esc && sg.width > width {
				// A cluster wider than the whole line can never fit;
				// substitute a 1-cell placeholder.
				sg = segment{text: Ellipsis, width: 1}
			}
			if !sg.esc && curW+sg.width > width && curW > 0 {
				emit()
			}
			cur.WriteString(sg.text)
			curW += sg.width
		}
		word, wordW = nil, 0
	}
	for _, sg := range segments(p) {
		if !sg.esc && sg.text == " " {
			placeWord()
			space.WriteString(" ")
			spW++
			continue
		}
		word = append(word, sg)
		wordW += sg.width
	}
	placeWord()
	lines = append(lines, cur.String())
	return lines
}

// ANSI emit helpers.

const (
	Reset = "\x1b[0m"
	Bold  = "\x1b[1m"
	Under = "\x1b[4m"
	Rev   = "\x1b[7m"
)

// FG returns the truecolor foreground sequence.
func FG(r, g, b uint8) string { return "\x1b[38;2;" + itoa(r) + ";" + itoa(g) + ";" + itoa(b) + "m" }

// BG returns the truecolor background sequence.
func BG(r, g, b uint8) string { return "\x1b[48;2;" + itoa(r) + ";" + itoa(g) + ";" + itoa(b) + "m" }

// Style wraps s in prefix and a reset; an empty prefix returns s unchanged.
func Style(prefix, s string) string {
	if prefix == "" || s == "" {
		return s
	}
	return prefix + s + Reset
}

// MoveTo returns the cursor-position sequence for a 1-based row and column.
func MoveTo(row, col int) string {
	return "\x1b[" + itoa(row) + ";" + itoa(col) + "H"
}

func itoa[T ~int | ~uint8](n T) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	v := int(n)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Spinner.

// SpinnerInterval is the time between spinner frames.
const SpinnerInterval = 100 * time.Millisecond

// SpinnerFrames are the animation frames, advanced every SpinnerInterval.
var SpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// SpinnerFrame returns the frame for an elapsed duration.
//
// While animations are off it returns StillGlyph, the glyph of a spinner that
// does not move (Requirements 22.44 and 22.45).
func SpinnerFrame(elapsed time.Duration) string {
	if animationsOff.Load() {
		return StillGlyph
	}
	if elapsed < 0 {
		elapsed = 0
	}
	return SpinnerFrames[int(elapsed/SpinnerInterval)%len(SpinnerFrames)]
}

// Rect is a cell rectangle.
type Rect struct{ X, Y, W, H int }

// NewRect builds a Rect, clamping negative sizes to 0.
func NewRect(x, y, w, h int) Rect {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return Rect{x, y, w, h}
}

// Inset shrinks r by n cells on every side.
func (r Rect) Inset(n int) Rect { return NewRect(r.X+n, r.Y+n, r.W-2*n, r.H-2*n) }

// SplitTop returns the top h rows and the remainder.
func (r Rect) SplitTop(h int) (top, rest Rect) {
	h = clamp(h, 0, r.H)
	return Rect{r.X, r.Y, r.W, h}, Rect{r.X, r.Y + h, r.W, r.H - h}
}

// SplitBottom returns the remainder and the bottom h rows.
func (r Rect) SplitBottom(h int) (rest, bottom Rect) {
	h = clamp(h, 0, r.H)
	return Rect{r.X, r.Y, r.W, r.H - h}, Rect{r.X, r.Y + r.H - h, r.W, h}
}

// SplitLeft returns the left w columns and the remainder.
func (r Rect) SplitLeft(w int) (left, rest Rect) {
	w = clamp(w, 0, r.W)
	return Rect{r.X, r.Y, w, r.H}, Rect{r.X + w, r.Y, r.W - w, r.H}
}

// SplitRight returns the remainder and the right w columns.
func (r Rect) SplitRight(w int) (rest, right Rect) {
	w = clamp(w, 0, r.W)
	return Rect{r.X, r.Y, r.W - w, r.H}, Rect{r.X + r.W - w, r.Y, w, r.H}
}

// Center returns a w by h rectangle centred in r, clamped to r.
func (r Rect) Center(w, h int) Rect {
	w, h = clamp(w, 0, r.W), clamp(h, 0, r.H)
	return Rect{r.X + (r.W-w)/2, r.Y + (r.H-h)/2, w, h}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Chunks breaks plain text into pieces of at most width cells, cutting between
// grapheme clusters and keeping every character (no ellipsis, no dropped
// spaces). A wide cluster that does not fit a width of 1 gets its own piece. It
// returns one empty piece for empty text.
func Chunks(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	var b strings.Builder
	w := 0
	for _, sg := range segments(s) {
		if sg.esc {
			b.WriteString(sg.text)
			continue
		}
		if w > 0 && w+sg.width > width {
			out = append(out, b.String())
			b.Reset()
			w = 0
		}
		b.WriteString(sg.text)
		w += sg.width
	}
	return append(out, b.String())
}
