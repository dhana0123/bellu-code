package timeline

import (
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Clickable links in the Timeline (Requirements 22.30 to 22.32). The inline hook
// underlines every address in the `info` token, the line decorator emits an
// OSC 8 hyperlink around it on terminals that support one, and LinkMap reads the
// underlined cells of the drawn rows to resolve a click, so a link that wraps
// over several rows opens the whole address from any of its cells.

// LinkKind tells what a Link_Span points at.
type LinkKind string

// Link kinds.
const (
	LinkURL     LinkKind = "url"
	LinkSession LinkKind = "session"
)

// LinkSpan is one address in a line of text. Start and End are byte offsets
// (End is exclusive). Target is the address, or the session identifier.
type LinkSpan struct {
	Start, End int
	Kind       LinkKind
	Target     string
}

var (
	urlPattern     = regexp.MustCompile("https?://[^\\s<>\"'`]+")
	urlTrailTrim   = regexp.MustCompile(`[),.;:!?\]]+$`)
	sessionPattern = regexp.MustCompile(`ses_[A-Za-z0-9]+`)
)

// DetectLinks returns the Link_Spans of one logical line, in order and without
// overlap. Inside inline code or a code block (inCode) there are none. An
// address is `http://` or `https://` followed by characters other than
// whitespace, `<`, `>`, quotes and backticks, without the trailing `),.;:!?]`,
// and must be a valid URL. A Core session identifier starts with `ses_`.
func DetectLinks(line string, inCode bool) []LinkSpan {
	if inCode || line == "" {
		return nil
	}
	var out []LinkSpan
	for _, m := range urlPattern.FindAllStringIndex(line, -1) {
		href := urlTrailTrim.ReplaceAllString(line[m[0]:m[1]], "")
		if !validURL(href) {
			continue
		}
		out = append(out, LinkSpan{Start: m[0], End: m[0] + len(href), Kind: LinkURL, Target: href})
	}
	for _, m := range sessionPattern.FindAllStringIndex(line, -1) {
		if m[0] > 0 && isIDByte(line[m[0]-1]) {
			continue // part of a longer word
		}
		if overlaps(out, m[0], m[1]) {
			continue
		}
		out = append(out, LinkSpan{Start: m[0], End: m[1], Kind: LinkSession, Target: line[m[0]:m[1]]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func isIDByte(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func overlaps(spans []LinkSpan, a, b int) bool {
	for _, s := range spans {
		if a < s.End && s.Start < b {
			return true
		}
	}
	return false
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ---- known sessions ----

var knownSessions = struct {
	mu sync.RWMutex
	fn func(id string) bool
}{}

// SetSessionKnown sets the predicate that tells whether the loaded session list
// holds a session. A session identifier it rejects stays plain text
// (Requirement 22.32). With no predicate no session identifier is a link.
func SetSessionKnown(fn func(id string) bool) {
	knownSessions.mu.Lock()
	knownSessions.fn = fn
	knownSessions.mu.Unlock()
}

func sessionKnown(id string) bool {
	knownSessions.mu.RLock()
	fn := knownSessions.fn
	knownSessions.mu.RUnlock()
	return fn != nil && fn(id)
}

// keepLink drops the session spans that the loaded session list does not hold.
func keepLink(s LinkSpan) bool { return s.Kind != LinkSession || sessionKnown(s.Target) }

// linkToken is the token of an underlined link.
const linkToken theme.Token = "info"

func init() { RegisterInlineHook(linkInline) }

// linkInline underlines the addresses of one paragraph. Consecutive plain spans
// are searched as one text, so an address that the Markdown parser split in
// two pieces is still found. Code spans, line breaks and spans that are
// already underlined are left alone.
func linkInline(_ InlineCtx, spans []InlineSpan) []InlineSpan {
	eligible := func(s InlineSpan) bool { return !s.Code && !s.Break && !s.Underline }
	out := make([]InlineSpan, 0, len(spans))
	for i := 0; i < len(spans); {
		if !eligible(spans[i]) {
			out = append(out, spans[i])
			i++
			continue
		}
		j := i
		var sb strings.Builder
		for j < len(spans) && eligible(spans[j]) {
			sb.WriteString(spans[j].Text)
			j++
		}
		var links []LinkSpan
		for _, l := range DetectLinks(sb.String(), false) {
			if keepLink(l) {
				links = append(links, l)
			}
		}
		if len(links) == 0 {
			out = append(out, spans[i:j]...)
		} else {
			out = append(out, splitLinks(spans[i:j], links)...)
		}
		i = j
	}
	return out
}

// splitLinks cuts the spans at the edges of the links and styles the pieces
// inside a link.
func splitLinks(spans []InlineSpan, links []LinkSpan) []InlineSpan {
	var out []InlineSpan
	off, li := 0, 0
	for _, s := range spans {
		start, end := off, off+len(s.Text)
		off = end
		pos := start
		for pos < end {
			for li < len(links) && links[li].End <= pos {
				li++
			}
			if li >= len(links) || links[li].Start >= end {
				out = append(out, piece(s, s.Text[pos-start:], false))
				break
			}
			l := links[li]
			if l.Start > pos {
				out = append(out, piece(s, s.Text[pos-start:l.Start-start], false))
				pos = l.Start
			}
			stop := min(l.End, end)
			out = append(out, piece(s, s.Text[pos-start:stop-start], true))
			pos = stop
		}
	}
	return out
}

func piece(s InlineSpan, text string, link bool) InlineSpan {
	s.Text = text
	if link {
		s.Underline, s.Token = true, linkToken
	}
	return s
}

// ---- reading links from drawn rows ----

// cell is one drawn cell of a styled line.
type cell struct {
	r          rune
	col, w     int
	ul         bool
	start, end int // byte range in the styled line
}

// parseCells walks a styled line and returns its cells with the underline
// state, skipping every escape sequence. Zero-width runes add no cell.
func parseCells(s string) []cell {
	var out []cell
	ul, col := false, 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) {
			switch s[i+1] {
			case '[':
				j := i + 2
				for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
					j++
				}
				if j < len(s) && s[j] == 'm' {
					ul = applySGR(ul, s[i+2:j])
				}
				i = min(j+1, len(s))
				continue
			case ']':
				j := i + 2
				for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
					j++
				}
				if j < len(s) && s[j] == 0x1b {
					j++
				}
				i = min(j+1, len(s))
				continue
			default:
				i += 2
				continue
			}
		}
		r, n := decodeRune(s[i:])
		w := render.Width(string(r))
		if w > 0 {
			out = append(out, cell{r: r, col: col, w: w, ul: ul, start: i, end: i + n})
			col += w
		}
		i += n
	}
	return out
}

func decodeRune(s string) (rune, int) {
	for i, r := range s {
		if i == 0 {
			n := len(string(r))
			if r == '\uFFFD' {
				n = 1
			}
			return r, n
		}
	}
	return 0, 1
}

// applySGR returns the underline state after the parameters of one SGR
// sequence.
func applySGR(ul bool, params string) bool {
	if params == "" {
		return false
	}
	p := strings.Split(params, ";")
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case "", "0":
			ul = false
		case "4":
			ul = true
		case "24":
			ul = false
		case "38", "48", "58":
			if i+1 < len(p) && p[i+1] == "5" {
				i += 2
			} else if i+1 < len(p) && p[i+1] == "2" {
				i += 4
			}
		}
	}
	return ul
}

// LinkCell is the cells of one Link_Span on one row: [Col0, Col1) of row Row.
type LinkCell struct {
	Row, Col0, Col1 int
	Kind            LinkKind
	Target          string
}

// wrapTolerance is how far from the right edge a row may end and still count
// as a row that the address wrapped over (a scrollbar column and a blank one
// sit at the edge).
const wrapTolerance = 4

type chainCell struct {
	row  int
	c    cell
	line int
}

// LinkMap returns the Link_Spans drawn in lines, one LinkCell per row of each
// span. width is the width the rows were wrapped at. An underlined run that
// reaches the right edge and is followed by an underlined run at the start of
// the text of the next row is one address.
func LinkMap(lines []string, width int) []LinkCell {
	rows := make([][]cell, len(lines))
	for i, l := range lines {
		rows[i] = parseCells(l)
	}
	return linkMapCells(rows, width)
}

// LinkMapIn is LinkMap for the columns [c0, c1) of screen rows that are wider
// than the Timeline: the columns of the result start at c0 and the width is
// c1-c0.
func LinkMapIn(lines []string, c0, c1 int) []LinkCell {
	rows := make([][]cell, len(lines))
	for i, l := range lines {
		for _, c := range parseCells(l) {
			if c.col >= c0 && c.col+c.w <= c1 {
				c.col -= c0
				rows[i] = append(rows[i], c)
			}
		}
	}
	return linkMapCells(rows, c1-c0)
}

// LinkAtIn returns the Link_Span under the cell (row, col) of the columns
// [c0, c1) of lines, with col counted from the left of the screen.
func LinkAtIn(lines []string, c0, c1, row, col int) (LinkCell, bool) {
	for _, lc := range LinkMapIn(lines, c0, c1) {
		if lc.Row == row && col-c0 >= lc.Col0 && col-c0 < lc.Col1 {
			return lc, true
		}
	}
	return LinkCell{}, false
}

func linkMapCells(rows [][]cell, width int) []LinkCell {
	var out []LinkCell
	var chain []chainCell
	flush := func() {
		if len(chain) > 0 {
			out = append(out, resolveChain(chain)...)
		}
		chain = nil
	}
	for row, cells := range rows {
		runs := underlinedRuns(cells)
		textStart := textStartCol(cells)
		for ri, run := range runs {
			if len(chain) > 0 && !(ri == 0 && run[0].col == textStart && chain[len(chain)-1].row == row-1) {
				flush()
			}
			for _, c := range run {
				chain = append(chain, chainCell{row: row, c: c})
			}
			last := run[len(run)-1]
			if ri != len(runs)-1 || last.col+last.w < width-wrapTolerance || textFollows(cells, last, width) {
				flush()
			}
		}
		if len(runs) == 0 {
			flush()
		}
	}
	flush()
	return out
}

// textFollows reports whether plain text follows the run ending in last before
// the two columns at the right edge (a scrollbar and a blank one), which means
// the address ended there and did not wrap onto the next row.
func textFollows(cells []cell, last cell, width int) bool {
	for _, c := range cells {
		if c.col >= last.col+last.w && c.col < width-2 && c.r != ' ' && !c.ul {
			return true
		}
	}
	return false
}
func underlinedRuns(cells []cell) [][]cell {
	var runs [][]cell
	var cur []cell
	for _, c := range cells {
		if c.ul && c.r != ' ' {
			cur = append(cur, c)
			continue
		}
		if len(cur) > 0 {
			runs = append(runs, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		runs = append(runs, cur)
	}
	return runs
}

// textStartCol is the column of the first cell of the text of a row: after the
// border glyphs of a gutter and the spaces that follow.
func textStartCol(cells []cell) int {
	var sb strings.Builder
	for _, c := range cells {
		sb.WriteRune(c.r)
	}
	plain := sb.String()
	skip := render.DecorationWidth(plain)
	for _, c := range cells {
		if c.col >= skip && c.r != ' ' {
			return c.col
		}
	}
	return 0
}

// resolveChain turns a chain of underlined cells into LinkCells. The text of
// the chain is searched for addresses; cells outside one are dropped.
func resolveChain(chain []chainCell) []LinkCell {
	var sb strings.Builder
	byteCell := make([]int, 0, len(chain)) // byte offset of each cell
	for _, cc := range chain {
		byteCell = append(byteCell, sb.Len())
		sb.WriteRune(cc.c.r)
	}
	var out []LinkCell
	for _, sp := range DetectLinks(sb.String(), false) {
		if !keepLink(sp) {
			continue
		}
		var cur *LinkCell
		for i, cc := range chain {
			if byteCell[i] < sp.Start || byteCell[i] >= sp.End {
				continue
			}
			if cur != nil && cur.Row == cc.row && cur.Col1 == cc.c.col {
				cur.Col1 = cc.c.col + cc.c.w
				continue
			}
			if cur != nil {
				out = append(out, *cur)
			}
			cur = &LinkCell{Row: cc.row, Col0: cc.c.col, Col1: cc.c.col + cc.c.w, Kind: sp.Kind, Target: sp.Target}
		}
		if cur != nil {
			out = append(out, *cur)
		}
	}
	return out
}

// LinkAt returns the Link_Span under the cell (row, col) of lines. Every cell of
// a span that wraps over rows resolves to the same target.
func LinkAt(lines []string, width, row, col int) (LinkCell, bool) {
	for _, lc := range LinkMap(lines, width) {
		if lc.Row == row && col >= lc.Col0 && col < lc.Col1 {
			return lc, true
		}
	}
	return LinkCell{}, false
}

// ---- OSC 8 ----

// Hyperlinks reports whether rows carry OSC 8 hyperlinks. It starts from the
// terminal the environment names and BELLU_TUI_HYPERLINKS (`0` or `1`) wins.
var Hyperlinks = HyperlinkSupport(os.Getenv)

// HyperlinkSupport reports whether the terminal that getenv describes is known
// to support OSC 8 hyperlinks.
func HyperlinkSupport(getenv func(string) string) bool {
	switch getenv("BELLU_TUI_HYPERLINKS") {
	case "0", "false":
		return false
	case "1", "true":
		return true
	}
	if getenv("TMUX") != "" || strings.HasPrefix(getenv("TERM"), "screen") || getenv("TERM") == "linux" {
		return false
	}
	switch getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "vscode", "ghostty", "Hyper", "rio":
		return true
	}
	if t := getenv("TERM"); t == "xterm-kitty" || t == "xterm-ghostty" || strings.HasPrefix(t, "alacritty-") || t == "alacritty" {
		return true
	}
	for _, k := range []string{"KITTY_WINDOW_ID", "WT_SESSION", "KONSOLE_VERSION", "ALACRITTY_LOG", "ALACRITTY_SOCKET"} {
		if getenv(k) != "" {
			return true
		}
	}
	if v, err := strconv.Atoi(getenv("VTE_VERSION")); err == nil && v >= 5000 {
		return true
	}
	return false
}

const (
	osc8Close = "\x1b]8;;\x1b\\"
)

func osc8Open(target string) string { return "\x1b]8;;" + target + "\x1b\\" }

func init() { RegisterLineDecorator(linkDecorator) }

// linkDecorator wraps the cells of every URL link of a row in an OSC 8
// hyperlink when the terminal supports it. The OSC 8 sequences have no width.
func linkDecorator(_ Row, ctx RowRenderCtx, lines []string) []string {
	if !Hyperlinks || len(lines) == 0 {
		return lines
	}
	var spans []LinkCell
	for _, lc := range LinkMap(lines, ctx.Width) {
		if lc.Kind == LinkURL && !strings.ContainsAny(lc.Target, "\x1b\x07") {
			spans = append(spans, lc)
		}
	}
	if len(spans) == 0 {
		return lines
	}
	out := append([]string(nil), lines...)
	for row := range out {
		var here []LinkCell
		for _, lc := range spans {
			if lc.Row == row {
				here = append(here, lc)
			}
		}
		if len(here) == 0 {
			continue
		}
		cells := parseCells(out[row])
		type ins struct {
			at  int
			txt string
		}
		var edits []ins
		for _, lc := range here {
			first, last := -1, -1
			for i, c := range cells {
				if c.col >= lc.Col0 && c.col < lc.Col1 {
					if first < 0 {
						first = i
					}
					last = i
				}
			}
			if first < 0 {
				continue
			}
			edits = append(edits, ins{cells[first].start, osc8Open(lc.Target)}, ins{cells[last].end, osc8Close})
		}
		sort.SliceStable(edits, func(i, j int) bool { return edits[i].at < edits[j].at })
		var sb strings.Builder
		prev := 0
		for _, e := range edits {
			sb.WriteString(out[row][prev:e.at])
			sb.WriteString(e.txt)
			prev = e.at
		}
		sb.WriteString(out[row][prev:])
		out[row] = sb.String()
	}
	return out
}
