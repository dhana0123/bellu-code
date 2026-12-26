package timeline

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

const maxSeqItems = 300

type seqPart struct{ id, name string }

type seqItem struct {
	// kind: 'm' message, 'n' note
	kind     byte
	from, to int  // participants; for a note, the first and last it covers
	side     byte // note: 'o' over, 'l' left of, 'r' right of
	text     string
	arrow    string // one of seqArrows
}

// seqArrows lists the supported arrows, longest first.
var seqArrows = []string{"-->>", "->>", "--x", "-x", "--)", "-)", "-->", "->"}

type seqParser struct {
	parts []seqPart
	index map[string]int
	items []seqItem
	auto  bool
}

// RenderSequence draws a mermaid sequenceDiagram as one column per
// participant with a box at the top and one arrow row per message. It returns
// ok=false for anything it cannot draw: loops, alternatives, unknown syntax,
// more than the item limit, or a drawing wider than width. It is a pure
// function and never panics.
func RenderSequence(src string, width int, p theme.Profile) (out []string, ok bool) {
	defer func() {
		if recover() != nil {
			out, ok = nil, false
		}
	}()
	if utf8.RuneCountInString(src) > MaxMathChars || width < 1 {
		return nil, false
	}
	sp, ok := parseSeq(src)
	if !ok || len(sp.parts) == 0 {
		return nil, false
	}
	g := layoutSeq(sp)
	if g == nil {
		return nil, false
	}
	out = g.lines(painter{p: p})
	if len(out) == 0 || widest(out) > width {
		return nil, false
	}
	return out, true
}

func (sp *seqParser) part(id string) int {
	if i, ok := sp.index[id]; ok {
		return i
	}
	sp.index[id] = len(sp.parts)
	sp.parts = append(sp.parts, seqPart{id: id, name: id})
	return len(sp.parts) - 1
}

func isIdent(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

func parseSeq(src string) (*seqParser, bool) {
	sp := &seqParser{index: map[string]int{}}
	header := false
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), ";"))
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !header {
			if line != "sequenceDiagram" {
				return nil, false
			}
			header = true
			continue
		}
		if len(sp.items) >= maxSeqItems || len(sp.parts) > 40 {
			return nil, false
		}
		if !sp.statement(line) {
			return nil, false
		}
	}
	return sp, header
}

func (sp *seqParser) statement(line string) bool {
	f := strings.Fields(line)
	switch f[0] {
	case "participant", "actor":
		rest := strings.TrimSpace(line[len(f[0]):])
		id, alias := rest, ""
		if a, b, ok := strings.Cut(rest, " as "); ok {
			id, alias = strings.TrimSpace(a), strings.TrimSpace(b)
		}
		if id == "" || strings.IndexFunc(id, func(r rune) bool { return !isIdent(r) }) >= 0 {
			return false
		}
		i := sp.part(id)
		if alias != "" {
			l, ok := cleanLabel(alias)
			if !ok {
				return false
			}
			sp.parts[i].name = strings.Join(l, " ")
		}
		return true
	case "autonumber":
		sp.auto = true
		return true
	case "activate", "deactivate", "title":
		return true
	case "Note", "note":
		return sp.note(line)
	}
	return sp.message(line)
}

func (sp *seqParser) note(line string) bool {
	rest := strings.TrimSpace(line[4:])
	var side byte
	switch {
	case strings.HasPrefix(rest, "over "):
		side, rest = 'o', rest[5:]
	case strings.HasPrefix(rest, "left of "):
		side, rest = 'l', rest[8:]
	case strings.HasPrefix(rest, "right of "):
		side, rest = 'r', rest[9:]
	default:
		return false
	}
	who, text, ok := strings.Cut(rest, ":")
	if !ok {
		return false
	}
	lines, ok := cleanLabel(text)
	if !ok {
		return false
	}
	ids := strings.Split(who, ",")
	if len(ids) > 2 || (side != 'o' && len(ids) != 1) {
		return false
	}
	var idx []int
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || strings.IndexFunc(id, func(r rune) bool { return !isIdent(r) }) >= 0 {
			return false
		}
		idx = append(idx, sp.part(id))
	}
	it := seqItem{kind: 'n', side: side, from: idx[0], to: idx[len(idx)-1], text: strings.Join(lines, " ")}
	if it.from > it.to {
		it.from, it.to = it.to, it.from
	}
	sp.items = append(sp.items, it)
	return true
}

func (sp *seqParser) message(line string) bool {
	c := &scan{s: []rune(line)}
	read := func() string {
		s := c.i
		for !c.eof() && isIdent(c.s[c.i]) {
			c.i++
		}
		return string(c.s[s:c.i])
	}
	a := read()
	c.ws()
	arrow := ""
	for _, ar := range seqArrows {
		if c.has(ar) {
			arrow = ar
			c.i += len(ar)
			break
		}
	}
	if a == "" || arrow == "" {
		return false
	}
	if c.has("+") || c.has("-") {
		c.i++
	}
	c.ws()
	b := read()
	if b == "" {
		return false
	}
	c.ws()
	text := ""
	if !c.eof() {
		if !c.has(":") {
			return false
		}
		text = strings.TrimSpace(string(c.s[c.i+1:]))
	}
	lines, ok := cleanLabel(text)
	if !ok {
		return false
	}
	sp.items = append(sp.items, seqItem{kind: 'm', from: sp.part(a), to: sp.part(b), text: strings.Join(lines, " "), arrow: arrow})
	return true
}

func layoutSeq(sp *seqParser) *dgrid {
	n := len(sp.parts)
	bw := make([]int, n)
	for i, p := range sp.parts {
		bw[i] = render.Width(p.name) + 4
	}
	labels := make([]string, len(sp.items))
	k := 0
	for i, it := range sp.items {
		labels[i] = it.text
		if it.kind == 'm' && sp.auto {
			k++
			labels[i] = strconv.Itoa(k) + ". " + it.text
		}
	}
	// dist[i] is the distance between the centers of columns i and i+1.
	dist := make([]int, max(n-1, 0))
	for i := range dist {
		dist[i] = bw[i] - bw[i]/2 + bw[i+1]/2 + 2
	}
	type need struct{ lo, hi, w int }
	var needs []need
	for i, it := range sp.items {
		w := render.Width(labels[i]) + 4
		switch {
		case it.kind == 'm' && it.from != it.to:
			needs = append(needs, need{min(it.from, it.to), max(it.from, it.to), w})
		case it.kind == 'n' && it.side == 'o' && it.from != it.to:
			needs = append(needs, need{it.from, it.to, w + 2})
		}
	}
	sort.SliceStable(needs, func(a, b int) bool { return needs[a].hi-needs[a].lo < needs[b].hi-needs[b].lo })
	for _, nd := range needs {
		sum := 0
		for i := nd.lo; i < nd.hi; i++ {
			sum += dist[i]
		}
		if sum < nd.w {
			dist[nd.lo] += nd.w - sum
		}
	}
	cx := make([]int, n)
	for i := 1; i < n; i++ {
		cx[i] = cx[i-1] + dist[i-1]
	}
	// Horizontal extent.
	lo, hi := 0, 0
	for i := range cx {
		lo, hi = min(lo, cx[i]-bw[i]/2), max(hi, cx[i]-bw[i]/2+bw[i])
	}
	for i, it := range sp.items {
		w := render.Width(labels[i])
		switch {
		case it.kind == 'm' && it.from == it.to:
			hi = max(hi, cx[it.from]+5+w)
		case it.kind == 'n':
			x0, x1 := noteSpan(it, cx, w)
			lo, hi = min(lo, x0), max(hi, x1)
		}
	}
	// Rows.
	rows := 3 + 1
	for _, it := range sp.items {
		switch {
		case it.kind == 'm' && it.from == it.to:
			rows += 3
		case it.kind == 'm':
			rows += 3
		default:
			rows += 2
		}
	}
	if (hi-lo)*rows > maxDiagramCells {
		return nil
	}
	off := -lo
	g := newGrid(hi-lo+1, rows)
	for i, p := range sp.parts {
		x := off + cx[i] - bw[i]/2
		g.text(x, 0, "┌"+strings.Repeat("─", bw[i]-2)+"┐", clsLine)
		g.text(x, 1, "│", clsLine)
		g.text(x+bw[i]-1, 1, "│", clsLine)
		g.text(x+2, 1, p.name, clsLabel)
		g.text(x, 2, "└"+strings.Repeat("─", bw[i]-2)+"┘", clsLine)
		g.line(off+cx[i], 3, off+cx[i], rows-1)
	}
	y := 4
	for i, it := range sp.items {
		w := render.Width(labels[i])
		switch {
		case it.kind == 'n':
			x0, x1 := noteSpan(it, cx, w)
			for x := x0; x < x1; x++ {
				g.c[y][x+off] = gcell{}
			}
			g.text(x0+off, y, "⟦ "+labels[i]+" ⟧", clsLabel)
			y += 2
		case it.from == it.to:
			x := off + cx[it.from]
			g.line(x, y, x+3, y)
			g.line(x+3, y, x+3, y+1)
			g.line(x+3, y+1, x, y+1)
			g.addBits(x, y, gU|gD)
			g.addBits(x, y+1, gU|gD)
			g.text(x+3+2, y, labels[i], clsLabel)
			g.text(x+1, y+1, seqHead(it.arrow, false), clsArrow)
			y += 3
		default:
			sx, tx := off+cx[it.from], off+cx[it.to]
			right := tx > sx
			g.line(sx, y+1, tx, y+1)
			if strings.HasPrefix(it.arrow, "--") {
				for x := min(sx, tx); x <= max(sx, tx); x++ {
					if g.c[y+1][x].bits == gL|gR && g.c[y+1][x].s == "" {
						g.c[y+1][x].s = "┄"
					}
				}
			}
			hx := tx - 1
			if !right {
				hx = tx + 1
			}
			if h := seqHead(it.arrow, right); h != "" {
				g.c[y+1][hx] = gcell{}
				g.text(hx, y+1, h, clsArrow)
			}
			lx := min(sx, tx) + 2
			g.text(lx, y, labels[i], clsLabel)
			y += 3
		}
	}
	return g
}

func noteSpan(it seqItem, cx []int, w int) (int, int) {
	box := w + 4 // "⟦ " + text + " ⟧"
	switch it.side {
	case 'l':
		return cx[it.from] - 2 - box, cx[it.from] - 2
	case 'r':
		return cx[it.from] + 2, cx[it.from] + 2 + box
	}
	mid := (cx[it.from] + cx[it.to]) / 2
	return mid - box/2, mid - box/2 + box
}

// seqHead is the arrow head of an arrow kind, for a line that points right
// or, with right false, left.
func seqHead(arrow string, right bool) string {
	switch {
	case strings.HasSuffix(arrow, "x"):
		return "✕"
	case strings.HasSuffix(arrow, ")"):
		if right {
			return "▷"
		}
		return "◁"
	case strings.HasSuffix(arrow, ">>"):
		if right {
			return "▶"
		}
		return "◀"
	}
	return ""
}
