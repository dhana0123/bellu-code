package render

import (
	"math"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Scrollbar glyphs (Requirement 22.4).
const (
	// ScrollTrack is the cell of the track, drawn in `border-weak-base`.
	ScrollTrack = "│"
	// ScrollThumbGlyph is the cell of the thumb, drawn in `text-weak`.
	ScrollThumbGlyph = "┃"
)

// ScrollThumb returns the first row (pos) and the length (size) of the thumb
// of a scrollbar whose track is track rows high, for content total rows high
// seen through a viewport of view rows at the given offset. size is
// max(1, round(track*view/total)) and pos is round((track-size)*offset/
// (total-view)), so the thumb touches the top at offset 0 and the bottom at
// the last offset. size is 0 (no thumb) when the content fits the viewport or
// a dimension is not positive. offset is clamped to 0..total-view.
func ScrollThumb(total, view, offset, track int) (pos, size int) {
	if track <= 0 || view <= 0 || total <= view {
		return 0, 0
	}
	size = int(math.Round(float64(track) * float64(view) / float64(total)))
	size = min(max(size, 1), track)
	last := total - view
	offset = min(max(offset, 0), last)
	pos = int(math.Round(float64(track-size) * float64(offset) / float64(last)))
	return min(max(pos, 0), track-size), size
}

// ScrollOffset is the inverse of ScrollThumb: the content offset for a thumb
// whose first row is pos. It is used to drag the thumb.
func ScrollOffset(total, view, track, pos int) int {
	if track <= 0 || view <= 0 || total <= view {
		return 0
	}
	_, size := ScrollThumb(total, view, 0, track)
	room := track - size
	if room <= 0 {
		return 0
	}
	pos = min(max(pos, 0), room)
	return int(math.Round(float64(pos) * float64(total-view) / float64(room)))
}

// TokenSGR is the SGR sequence that sets the foreground to a theme token for
// the profile, "" when the profile has no color or the token is unknown.
func TokenSGR(p theme.Profile, tok theme.Token) string {
	if p.NoColor || p.Theme == nil {
		return ""
	}
	d := p.Depth
	if !d.Valid() {
		d = theme.Truecolor
	}
	c, err := p.Theme.Color(p.Mode, tok)
	if err != nil {
		return ""
	}
	q, idx := theme.Quantize(c, d)
	var code string
	switch d {
	case theme.Color256:
		code = "38;5;" + strconv.Itoa(idx)
	case theme.Color16:
		if idx < 8 {
			code = strconv.Itoa(30 + idx)
		} else {
			code = strconv.Itoa(90 + idx - 8)
		}
	default:
		code = "38;2;" + strconv.Itoa(int(q.R)) + ";" + strconv.Itoa(int(q.G)) + ";" + strconv.Itoa(int(q.B))
	}
	return "\x1b[" + code + "m"
}

// TokenBGSGR is the SGR sequence that sets the background to a theme token,
// "" when the profile has no color or the token is unknown.
func TokenBGSGR(p theme.Profile, tok theme.Token) string {
	fg := TokenSGR(p, tok)
	switch {
	case fg == "":
		return ""
	case strings.HasPrefix(fg, "\x1b[38;"):
		return "\x1b[48;" + fg[len("\x1b[38;"):]
	}
	// A 16-color code: 30-37 become 40-47 and 90-97 become 100-107.
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(fg, "\x1b["), "m"))
	if err != nil {
		return ""
	}
	return "\x1b[" + strconv.Itoa(n+10) + "m"
}

// BGToFG turns a background SGR of TokenBGSGR into the same color as the
// foreground, "" for an empty or unknown sequence.
func BGToFG(bg string) string {
	switch {
	case bg == "":
		return ""
	case strings.HasPrefix(bg, "\x1b[48;"):
		return "\x1b[38;" + bg[len("\x1b[48;"):]
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(bg, "\x1b["), "m"))
	if err != nil {
		return ""
	}
	return "\x1b[" + strconv.Itoa(n-10) + "m"
}

// ScrollbarCells returns the cells of a scrollbar track rows high: `┃` in the
// `text-weak` token for the thumb and `│` in the `border-weak-base` token for
// the rest. With size 0 (no thumb) it returns blank cells.
func ScrollbarCells(p theme.Profile, track, pos, size int) []string {
	if track <= 0 {
		return nil
	}
	out := make([]string, track)
	trackSGR := TokenSGR(p, "border-weak-base")
	thumbSGR := TokenSGR(p, "text-weak")
	for i := range out {
		switch {
		case size <= 0:
			out[i] = " "
		case i >= pos && i < pos+size:
			out[i] = Style(thumbSGR, ScrollThumbGlyph)
		default:
			out[i] = Style(trackSGR, ScrollTrack)
		}
	}
	return out
}
