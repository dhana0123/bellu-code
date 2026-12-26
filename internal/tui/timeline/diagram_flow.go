package timeline

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Limits of the diagram renderers. A diagram over a limit is drawn as source.
const (
	maxDiagramNodes = 60
	maxDiagramEdges = 150
	maxDiagramCells = 200000
)

// ---- character grid shared by the flowchart and sequence renderers ----

const (
	gU uint8 = 1 << iota
	gD
	gL
	gR
)

const (
	clsNone uint8 = iota
	clsLine
	clsLabel
	clsArrow
)

var junctions = [16]string{" ", "│", "│", "│", "─", "┘", "┐", "┤", "─", "└", "┌", "├", "─", "┴", "┬", "┼"}

type gcell struct {
	s    string // text of the cell; "" when it only holds line bits; "\x00" after a wide rune
	bits uint8
	cls  uint8
}

type dgrid struct {
	w, h int
	c    [][]gcell
}

func newGrid(w, h int) *dgrid {
	g := &dgrid{w: w, h: h, c: make([][]gcell, h)}
	for y := range g.c {
		g.c[y] = make([]gcell, w)
	}
	return g
}

func (g *dgrid) in(x, y int) bool { return x >= 0 && y >= 0 && x < g.w && y < g.h }

func (g *dgrid) blank(x, y int) bool {
	return g.in(x, y) && g.c[y][x].s == "" && g.c[y][x].bits == 0
}

func (g *dgrid) addBits(x, y int, b uint8) {
	if !g.in(x, y) {
		return
	}
	c := &g.c[y][x]
	c.bits |= b
	if c.cls == clsNone {
		c.cls = clsLine
	}
}

// line draws a horizontal or vertical segment that joins the lines it meets.
func (g *dgrid) line(x1, y1, x2, y2 int) {
	switch {
	case y1 == y2:
		lo, hi := min(x1, x2), max(x1, x2)
		for x := lo; x <= hi; x++ {
			var b uint8
			if x > lo {
				b |= gL
			}
			if x < hi {
				b |= gR
			}
			g.addBits(x, y1, b)
		}
	case x1 == x2:
		lo, hi := min(y1, y2), max(y1, y2)
		for y := lo; y <= hi; y++ {
			var b uint8
			if y > lo {
				b |= gU
			}
			if y < hi {
				b |= gD
			}
			g.addBits(x1, y, b)
		}
	}
}

// text puts s on row y from column x and returns the number of cells used.
func (g *dgrid) text(x, y int, s string, cls uint8) int {
	used := 0
	for _, r := range s {
		w := render.Width(string(r))
		if w == 0 {
			if g.in(x+used-1, y) && g.c[y][x+used-1].s != "" {
				g.c[y][x+used-1].s += string(r)
			}
			continue
		}
		if g.in(x+used, y) {
			g.c[y][x+used] = gcell{s: string(r), cls: cls}
		}
		if w == 2 && g.in(x+used+1, y) {
			g.c[y][x+used+1] = gcell{s: "\x00", cls: cls}
		}
		used += w
	}
	return used
}

func (g *dgrid) lines(pt painter) []string {
	var out []string
	for y := 0; y < g.h; y++ {
		last := -1
		for x := 0; x < g.w; x++ {
			if c := g.c[y][x]; c.s != "" || c.bits != 0 {
				last = x
			}
		}
		var b strings.Builder
		var run strings.Builder
		cur := clsNone
		flush := func() {
			b.WriteString(pt.paint(style{tok: classToken(cur)}, run.String()))
			run.Reset()
		}
		for x := 0; x <= last; x++ {
			c := g.c[y][x]
			if c.s == "\x00" {
				continue
			}
			str, cls := c.s, c.cls
			if str == "" {
				str = junctions[c.bits&15]
				if c.bits == 0 {
					cls = clsNone
				}
			}
			if cls != cur {
				flush()
				cur = cls
			}
			run.WriteString(str)
		}
		flush()
		out = append(out, b.String())
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func classToken(c uint8) theme.Token {
	switch c {
	case clsLine:
		return "text-weak"
	case clsLabel:
		return "text-strong"
	case clsArrow:
		return "primary"
	}
	return ""
}

// widest returns the width of the widest line.
func widest(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, render.Width(l))
	}
	return w
}

// cleanLabel removes characters a terminal would act on and turns <br> into
// line breaks. ok is false for control characters.
func cleanLabel(s string) ([]string, bool) {
	for _, br := range []string{"<br/>", "<br />", "<br>", "<BR/>", "<BR>"} {
		s = strings.ReplaceAll(s, br, "\n")
	}
	s = strings.ReplaceAll(s, "\t", " ")
	var out []string
	for _, l := range strings.Split(s, "\n") {
		for _, r := range l {
			if unicode.IsControl(r) || r == utf8.RuneError {
				return nil, false
			}
		}
		out = append(out, strings.TrimSpace(l))
	}
	return out, true
}

// ---- flowchart ----

type fNode struct {
	id    string
	lines []string
	shape byte // 'r' rectangle, 'o' rounded, 'd' decision
}

type fEdge struct {
	from, to           int
	label              string
	headEnd, headStart bool
}

type flowParser struct {
	nodes []*fNode
	index map[string]int
	edges []fEdge
}

// RenderFlow draws a mermaid flowchart (graph or flowchart, direction TD, TB
// or LR) as boxes joined by lines in box-drawing characters. It returns
// ok=false for anything it cannot draw: another diagram type or direction,
// subgraphs, unknown syntax, more than the node or edge limits, or a drawing
// wider than width. It is a pure function and never panics.
func RenderFlow(src string, width int, p theme.Profile) (out []string, ok bool) {
	defer func() {
		if recover() != nil {
			out, ok = nil, false
		}
	}()
	if utf8.RuneCountInString(src) > MaxMathChars || width < 1 {
		return nil, false
	}
	lr, fp, ok := parseFlow(src)
	if !ok || len(fp.nodes) == 0 {
		return nil, false
	}
	g, ok := layoutFlow(fp, lr)
	if !ok {
		return nil, false
	}
	out = g.lines(painter{p: p})
	if len(out) == 0 || widest(out) > width {
		return nil, false
	}
	return out, true
}

func parseFlow(src string) (lr bool, fp *flowParser, ok bool) {
	fp = &flowParser{index: map[string]int{}}
	header := false
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !header {
			f := strings.Fields(strings.TrimSuffix(line, ";"))
			if len(f) == 0 || (f[0] != "graph" && f[0] != "flowchart") || len(f) > 2 {
				return false, nil, false
			}
			if len(f) == 2 {
				switch f[1] {
				case "TD", "TB":
				case "LR":
					lr = true
				default:
					return false, nil, false
				}
			}
			header = true
			continue
		}
		for _, st := range splitStatements(line) {
			if !fp.statement(st) {
				return false, nil, false
			}
		}
	}
	return lr, fp, header && len(fp.edges) <= maxDiagramEdges && len(fp.nodes) <= maxDiagramNodes
}

func splitStatements(line string) []string {
	var out []string
	depth, quote, start := 0, false, 0
	for i, r := range line {
		switch {
		case r == '"':
			quote = !quote
		case quote:
		case r == '[' || r == '(' || r == '{':
			depth++
		case r == ']' || r == ')' || r == '}':
			depth--
		case r == ';' && depth <= 0:
			out = append(out, line[start:i])
			start = i + 1
		}
	}
	return append(out, line[start:])
}

type scan struct {
	s []rune
	i int
}

func (c *scan) eof() bool { return c.i >= len(c.s) }
func (c *scan) ws() {
	for !c.eof() && unicode.IsSpace(c.s[c.i]) {
		c.i++
	}
}
func (c *scan) has(p string) bool {
	rs := []rune(p)
	if c.i+len(rs) > len(c.s) {
		return false
	}
	for k, r := range rs {
		if c.s[c.i+k] != r {
			return false
		}
	}
	return true
}

// until returns the text up to the first occurrence of end and moves past it.
func (c *scan) until(end string) (string, bool) {
	for j := c.i; j < len(c.s); j++ {
		save := c.i
		c.i = j
		if c.has(end) {
			t := string(c.s[save:j])
			c.i = j + len([]rune(end))
			return t, true
		}
		c.i = save
	}
	return "", false
}

func (fp *flowParser) statement(st string) bool {
	st = strings.TrimSpace(st)
	if st == "" || strings.HasPrefix(st, "%%") {
		return true
	}
	first := strings.Fields(st)[0]
	switch first {
	case "style", "classDef", "class", "linkStyle":
		return true
	case "subgraph", "end", "click", "direction", "accTitle", "accDescr", "title":
		return false
	}
	c := &scan{s: []rune(st)}
	prev, ok := fp.node(c)
	if !ok {
		return false
	}
	for {
		c.ws()
		if c.eof() {
			return true
		}
		e, ok := parseEdgeOp(c)
		if !ok {
			return false
		}
		c.ws()
		next, ok := fp.node(c)
		if !ok {
			return false
		}
		e.from, e.to = prev, next
		fp.edges = append(fp.edges, e)
		prev = next
	}
}

var shapes = []struct {
	open, close string
	shape       byte
}{
	{"((", "))", 'o'}, {"([", "])", 'o'}, {"[[", "]]", 'r'}, {"[(", ")]", 'r'}, {"{{", "}}", 'd'},
	{"[", "]", 'r'}, {"(", ")", 'o'}, {"{", "}", 'd'}, {">", "]", 'r'},
}

func (fp *flowParser) node(c *scan) (int, bool) {
	start := c.i
	for !c.eof() && (unicode.IsLetter(c.s[c.i]) || unicode.IsDigit(c.s[c.i]) || c.s[c.i] == '_') {
		c.i++
	}
	if c.i == start {
		return 0, false
	}
	id := string(c.s[start:c.i])
	var label string
	shape := byte(0)
	for _, sh := range shapes {
		if !c.has(sh.open) {
			continue
		}
		c.i += len([]rune(sh.open))
		c.ws()
		var ok bool
		if c.has(`"`) {
			c.i++
			label, ok = c.until(`"`)
			c.ws()
			if !ok || !c.has(sh.close) {
				return 0, false
			}
			c.i += len([]rune(sh.close))
		} else if label, ok = c.until(sh.close); !ok {
			return 0, false
		}
		shape = sh.shape
		break
	}
	if c.has(":::") {
		c.i += 3
		for !c.eof() && (unicode.IsLetter(c.s[c.i]) || unicode.IsDigit(c.s[c.i]) || c.s[c.i] == '_' || c.s[c.i] == '-') {
			c.i++
		}
	}
	idx, have := fp.index[id]
	if !have {
		if len(fp.nodes) >= maxDiagramNodes {
			return 0, false
		}
		idx = len(fp.nodes)
		fp.index[id] = idx
		fp.nodes = append(fp.nodes, &fNode{id: id, lines: []string{id}, shape: 'r'})
	}
	if shape != 0 {
		lines, ok := cleanLabel(label)
		if !ok {
			return 0, false
		}
		if strings.TrimSpace(strings.Join(lines, "")) != "" {
			fp.nodes[idx].lines = lines
		}
		fp.nodes[idx].shape = shape
	}
	return idx, true
}

// parseEdgeOp reads a link such as -->, ---, -.->, ==>, <-->, -- text --> or
// -->|text|.
func parseEdgeOp(c *scan) (fEdge, bool) {
	var e fEdge
	if c.has("<") {
		e.headStart = true
		c.i++
	}
	start := c.i
	for !c.eof() && strings.ContainsRune("-=.>", c.s[c.i]) {
		c.i++
	}
	op := string(c.s[start:c.i])
	switch op {
	case "--", "==", "-.":
		// -- text --> form
		if c.eof() || !unicode.IsSpace(c.s[c.i]) || e.headStart {
			return e, false
		}
		var closers []string
		switch op {
		case "--":
			closers = []string{"-->", "---"}
		case "==":
			closers = []string{"==>", "==="}
		default:
			closers = []string{".->", ".-"}
		}
		best, bestEnd := -1, ""
		for _, cl := range closers {
			save := c.i
			if t, ok := c.until(cl); ok {
				if best < 0 || len(t) < best {
					best, bestEnd = len(t), cl
				}
			}
			c.i = save
		}
		if best < 0 {
			return e, false
		}
		t, _ := c.until(bestEnd)
		e.label = strings.Trim(strings.TrimSpace(t), `"`)
		e.headEnd = strings.HasSuffix(bestEnd, ">")
	default:
		if !validLinkOp(op) {
			return e, false
		}
		e.headEnd = strings.HasSuffix(op, ">")
		if c.has("|") {
			c.i++
			t, ok := c.until("|")
			if !ok {
				return e, false
			}
			e.label = strings.Trim(strings.TrimSpace(t), `"`)
		}
	}
	lines, ok := cleanLabel(e.label)
	if !ok {
		return e, false
	}
	e.label = strings.Join(lines, " ")
	return e, true
}

func validLinkOp(op string) bool {
	op = strings.TrimSuffix(op, ">")
	switch {
	case len(op) >= 2 && strings.Trim(op, "-") == "":
		return true
	case len(op) >= 2 && strings.Trim(op, "=") == "":
		return true
	case len(op) >= 3 && op[0] == '-' && op[len(op)-1] == '-' && strings.Trim(op[1:len(op)-1], ".") == "":
		return true
	}
	return false
}

// ---- layout ----

type fItem struct {
	node        int // index in nodes, -1 for the dummy of a long edge
	layer       int
	main, cross int // size
	cs, ms      int // start on the cross and main axes
	w, h        int
}

type fSeg struct {
	u, v      int // items
	edge      int
	first     bool
	last      bool
	lane      int
	cu, cv    int
	headStart bool
	headEnd   bool
}

func layoutFlow(fp *flowParser, lr bool) (*dgrid, bool) {
	n := len(fp.nodes)
	// Back edges: DFS in node order.
	adj := make([][]int, n)
	for i, e := range fp.edges {
		if e.from == e.to {
			return nil, false
		}
		adj[e.from] = append(adj[e.from], i)
	}
	state := make([]int, n)
	back := make([]bool, len(fp.edges))
	var dfs func(u int)
	dfs = func(u int) {
		state[u] = 1
		for _, ei := range adj[u] {
			switch v := fp.edges[ei].to; state[v] {
			case 0:
				dfs(v)
			case 1:
				back[ei] = true
			}
		}
		state[u] = 2
	}
	for u := 0; u < n; u++ {
		if state[u] == 0 {
			dfs(u)
		}
	}
	type eff struct{ a, b, edge int }
	var effs []eff
	preds := make([][]int, n)
	for i, e := range fp.edges {
		a, b := e.from, e.to
		if back[i] {
			a, b = b, a
		}
		effs = append(effs, eff{a, b, i})
		preds[b] = append(preds[b], a)
	}
	rank := make([]int, n)
	done := make([]bool, n)
	var rk func(v int) int
	rk = func(v int) int {
		if done[v] {
			return rank[v]
		}
		done[v] = true
		r := 0
		for _, a := range preds[v] {
			r = max(r, rk(a)+1)
		}
		rank[v] = r
		return r
	}
	layers := 0
	for v := 0; v < n; v++ {
		layers = max(layers, rk(v)+1)
	}
	// Items.
	var items []*fItem
	byLayer := make([][]int, layers)
	for v, nd := range fp.nodes {
		w := 0
		for _, l := range nd.lines {
			w = max(w, render.Width(l))
		}
		it := &fItem{node: v, layer: rank[v], w: w + 4, h: len(nd.lines) + 2}
		items = append(items, it)
		byLayer[rank[v]] = append(byLayer[rank[v]], len(items)-1)
	}
	var segs []fSeg
	for _, ef := range effs {
		e := fp.edges[ef.edge]
		prev := ef.a
		for l := rank[ef.a] + 1; l <= rank[ef.b]; l++ {
			var cur int
			if l == rank[ef.b] {
				cur = ef.b
			} else {
				items = append(items, &fItem{node: -1, layer: l, w: 1, h: 1})
				cur = len(items) - 1
				byLayer[l] = append(byLayer[l], cur)
			}
			first, last := l == rank[ef.a]+1, l == rank[ef.b]
			s := fSeg{u: prev, v: cur, edge: ef.edge, first: first, last: last, lane: -1}
			// head at the layout end of the edge: the reversed edge points the other way.
			if back[ef.edge] {
				s.headStart = last && e.headEnd
				s.headEnd = first && e.headStart
			} else {
				s.headEnd = last && e.headEnd
				s.headStart = first && e.headStart
			}
			segs = append(segs, s)
			prev = cur
		}
	}
	for _, it := range items {
		if lr {
			it.main, it.cross = it.w, it.h
		} else {
			it.main, it.cross = it.h, it.w
		}
	}
	// Order inside the layers: barycenter sweeps.
	pos := make([]float64, len(items))
	setPos := func() {
		for _, l := range byLayer {
			for k, id := range l {
				pos[id] = float64(k)
			}
		}
	}
	setPos()
	sweep := func(down bool) {
		for li := 0; li < layers; li++ {
			l := li
			if !down {
				l = layers - 1 - li
			}
			nb := map[int][]int{}
			for _, s := range segs {
				if down && items[s.v].layer == l {
					nb[s.v] = append(nb[s.v], s.u)
				}
				if !down && items[s.u].layer == l {
					nb[s.u] = append(nb[s.u], s.v)
				}
			}
			key := map[int]float64{}
			for _, id := range byLayer[l] {
				if ns := nb[id]; len(ns) > 0 {
					t := 0.0
					for _, x := range ns {
						t += pos[x]
					}
					key[id] = t / float64(len(ns))
				} else {
					key[id] = pos[id]
				}
			}
			sort.SliceStable(byLayer[l], func(a, b int) bool { return key[byLayer[l][a]] < key[byLayer[l][b]] })
			for k, id := range byLayer[l] {
				pos[id] = float64(k)
			}
		}
	}
	for i := 0; i < 4; i++ {
		sweep(true)
		sweep(false)
	}
	// Cross coordinates.
	gapC := 3
	if lr {
		gapC = 1
	}
	extent := make([]int, layers)
	maxExt := 0
	for l, ids := range byLayer {
		t := 0
		for k, id := range ids {
			if k > 0 {
				t += gapC
			}
			items[id].cs = t
			t += items[id].cross
		}
		extent[l] = t
		maxExt = max(maxExt, t)
	}
	for l, ids := range byLayer {
		off := (maxExt - extent[l]) / 2
		for _, id := range ids {
			items[id].cs += off
		}
	}
	center := func(id int) int { return items[id].cs + items[id].cross/2 }
	// Lanes and main coordinates.
	labelW := 0
	for _, e := range fp.edges {
		labelW = max(labelW, render.Width(e.label))
	}
	layerMain := make([]int, layers)
	for l, ids := range byLayer {
		for _, id := range ids {
			layerMain[l] = max(layerMain[l], items[id].main)
		}
	}
	gap := make([]int, max(layers-1, 0))
	for l := 0; l+1 < layers; l++ {
		var in []int
		labelled := false
		for si, s := range segs {
			if items[s.u].layer != l {
				continue
			}
			segs[si].cu, segs[si].cv = center(s.u), center(s.v)
			in = append(in, si)
			if s.first && fp.edges[s.edge].label != "" {
				labelled = true
			}
		}
		sort.SliceStable(in, func(a, b int) bool {
			return min(segs[in[a]].cu, segs[in[a]].cv) < min(segs[in[b]].cu, segs[in[b]].cv)
		})
		var laneEnd [](int)
		lanes := 0
		for _, si := range in {
			s := &segs[si]
			if s.cu == s.cv {
				continue
			}
			lo, hi := min(s.cu, s.cv), max(s.cu, s.cv)
			k := 0
			for k < len(laneEnd) && laneEnd[k] >= lo {
				k++
			}
			if k == len(laneEnd) {
				laneEnd = append(laneEnd, 0)
			}
			laneEnd[k] = hi
			s.lane = k
			lanes = max(lanes, k+1)
		}
		g := lanes + 2
		if labelled {
			if lr {
				g = max(g, labelW+2)
			} else {
				g++
			}
		}
		gap[l] = g
	}
	ms := 0
	for l := 0; l < layers; l++ {
		for _, id := range byLayer[l] {
			items[id].ms = ms
		}
		ms += layerMain[l]
		if l+1 < layers {
			ms += gap[l]
		}
	}
	mainLen, crossLen := ms, maxExt
	gw, gh := crossLen, mainLen
	if lr {
		gw, gh = mainLen, crossLen
	}
	gw += labelW + 4
	if gw*gh > maxDiagramCells || gw > 4000 {
		return nil, false
	}
	g := newGrid(gw, gh)
	at := func(m, c int) (int, int) {
		if lr {
			return m, c
		}
		return c, m
	}
	abs := func(m1, c1, m2, c2 int) {
		x1, y1 := at(m1, c1)
		x2, y2 := at(m2, c2)
		g.line(x1, y1, x2, y2)
	}
	// Boxes.
	for _, it := range items {
		if it.node < 0 {
			if layers > 0 {
				abs(it.ms, center(indexOf(items, it)), it.ms+layerMain[it.layer]-1, center(indexOf(items, it)))
			}
			continue
		}
		x, y := at(it.ms, it.cs)
		drawBox(g, x, y, it.w, it.h, fp.nodes[it.node])
	}
	headEnd, headStart := "▼", "▲"
	if lr {
		headEnd, headStart = "▶", "◀"
	}
	paths := map[int][][2]int{}
	for _, s := range segs {
		l := items[s.u].layer
		y0 := items[s.u].ms + layerMain[l] // first row of the gap
		ya := items[s.u].ms + items[s.u].main
		if items[s.u].node < 0 {
			ya = items[s.u].ms
		}
		yb := y0 + gap[l] - 1
		if s.lane < 0 {
			abs(ya, s.cu, yb, s.cv)
		} else {
			yj := y0 + 1 + s.lane
			abs(ya, s.cu, yj, s.cu)
			abs(yj, s.cu, yj, s.cv)
			abs(yj, s.cv, yb, s.cv)
		}
		if s.headEnd {
			x, y := at(yb, s.cv)
			g.text(x, y, headEnd, clsArrow)
		}
		if s.headStart {
			x, y := at(y0, s.cu)
			g.text(x, y, headStart, clsArrow)
		}
		if s.first {
			// cells of the path, for the label
			rows := []int{ya}
			for r := ya; r <= yb; r++ {
				rows = append(rows, r)
			}
			for _, r := range rows {
				x, y := at(r, s.cu)
				paths[s.edge] = append(paths[s.edge], [2]int{x, y})
			}
			if s.lane >= 0 {
				yj := y0 + 1 + s.lane
				lo, hi := min(s.cu, s.cv), max(s.cu, s.cv)
				for c := lo; c <= hi; c++ {
					x, y := at(yj, c)
					paths[s.edge] = append(paths[s.edge], [2]int{x, y})
				}
				for r := yj; r <= yb; r++ {
					x, y := at(r, s.cv)
					paths[s.edge] = append(paths[s.edge], [2]int{x, y})
				}
			}
		}
	}
	// Labels.
	for ei, e := range fp.edges {
		if e.label == "" {
			continue
		}
		w := render.Width(e.label)
		placed := false
		pp := paths[ei]
		for k := len(pp) - 1; k >= 0 && !placed; k-- { // from the target end
			x, y := pp[k][0], pp[k][1]
			cands := [][2]int{{x + 2, y}, {x - w - 1, y}, {x - w/2, y - 1}, {x - w/2, y + 1}}
			if lr {
				cands = [][2]int{{x - w/2, y - 1}, {x - w/2, y + 1}, {x + 2, y}, {x - w - 1, y}}
			}
			for _, cand := range cands {
				if labelFits(g, cand[0], cand[1], w) {
					g.text(cand[0], cand[1], e.label, clsLabel)
					placed = true
					break
				}
			}
		}
		if !placed {
			return nil, false
		}
	}
	return g, true
}

func indexOf(items []*fItem, it *fItem) int {
	for i, x := range items {
		if x == it {
			return i
		}
	}
	return -1
}

// labelFits reports whether w cells from (x, y) and the cells next to them
// are free of text and lines.
func labelFits(g *dgrid, x, y, w int) bool {
	for i := -1; i <= w; i++ {
		if !g.in(x+i, y) {
			if i >= 0 && i < w {
				return false
			}
			continue
		}
		c := g.c[y][x+i]
		if i >= 0 && i < w && (c.s != "" || c.bits != 0) {
			return false
		}
		if (i < 0 || i >= w) && c.s != "" {
			return false
		}
	}
	return true
}

func drawBox(g *dgrid, x, y, w, h int, nd *fNode) {
	tl, tr, bl, br := "┌", "┐", "└", "┘"
	switch nd.shape {
	case 'o':
		tl, tr, bl, br = "╭", "╮", "╰", "╯"
	case 'd':
		tl, tr, bl, br = "◇", "◇", "◇", "◇"
	}
	bar := strings.Repeat("─", w-2)
	g.text(x, y, tl+bar+tr, clsLine)
	g.text(x, y+h-1, bl+bar+br, clsLine)
	inner := w - 4
	for i, l := range nd.lines {
		g.text(x, y+1+i, "│", clsLine)
		g.text(x+w-1, y+1+i, "│", clsLine)
		g.text(x+2+(inner-render.Width(l))/2, y+1+i, l, clsLabel)
	}
}
