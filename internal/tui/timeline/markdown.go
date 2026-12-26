package timeline

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

var md = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough))

// style is the text appearance of one run.
type style struct {
	tok                                theme.Token
	bold, italic, under, strike, faint bool
}

// run is a piece of inline text with one style. brk marks a hard line break.
type run struct {
	text string
	st   style
	brk  bool
	code bool // text of an inline code span; inline hooks leave it alone
}

// painter turns styles into SGR sequences for one terminal profile.
// A non-empty mute token replaces the
// color of every run, so one muted color covers text, code and headings while
// bold, italic, strike-through and underline stay (Requirement 21.84).
type painter struct {
	p    theme.Profile
	mute theme.Token
}

func (pt painter) sgr(st style) string {
	var codes []string
	if st.bold {
		codes = append(codes, "1")
	}
	if st.faint {
		codes = append(codes, "2")
	}
	if st.italic {
		codes = append(codes, "3")
	}
	if st.under {
		codes = append(codes, "4")
	}
	if st.strike {
		codes = append(codes, "9")
	}
	tok := st.tok
	if pt.mute != "" {
		tok = pt.mute
	}
	if tok != "" && !pt.p.NoColor && pt.p.Theme != nil {
		d := pt.p.Depth
		if !d.Valid() {
			d = theme.Truecolor
		}
		if c, err := pt.p.Theme.Color(pt.p.Mode, tok); err == nil {
			q, idx := theme.Quantize(c, d)
			switch d {
			case theme.Color256:
				codes = append(codes, "38;5;"+strconv.Itoa(idx))
			case theme.Color16:
				if idx < 8 {
					codes = append(codes, strconv.Itoa(30+idx))
				} else {
					codes = append(codes, strconv.Itoa(90+idx-8))
				}
			default:
				codes = append(codes, fmt.Sprintf("38;2;%d;%d;%d", q.R, q.G, q.B))
			}
		}
	}
	if len(codes) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

func (pt painter) paint(st style, s string) string {
	if s == "" {
		return s
	}
	return render.Style(pt.sgr(st), s)
}

func (pt painter) line(runs []run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(pt.paint(r.st, r.text))
	}
	return b.String()
}

// RenderMarkdown renders complete Markdown to styled lines no wider than
// width cells. The source is split into blocks and each block is parsed on its
// own, which is what makes incremental rendering (MarkdownStream) equal to
// rendering the whole text.
func RenderMarkdown(src string, width int, p theme.Profile) []string {
	if width < 1 {
		width = 1
	}
	pt := painter{p: p}
	var out []string
	for _, b := range splitBlocks(src) {
		out = appendBlock(out, renderBlockText(b, width, pt))
	}
	return out
}

func appendBlock(out, lines []string) []string {
	if len(lines) == 0 {
		return out
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	return append(out, lines...)
}

func renderBlockText(block string, width int, pt painter) []string {
	if hasCodeBlockHook("$$") {
		if src, closed, ok := dollarBlock(block); ok {
			if lines, ok := codeBlockHook("$$", src, width, pt.p, !closed); ok {
				return lines
			}
		}
	}
	src := []byte(block)
	doc := md.Parser().Parse(text.NewReader(src))
	ch, _ := openFence(block)
	r := &renderer{src: src, pt: pt, open: ch != 0}
	return r.blocks(doc, width, 0)
}

type renderer struct {
	src  []byte
	pt   painter
	open bool // the block ends inside an unclosed fence (it is still streaming)
}

var bullets = [...]string{"•", "◦", "▪", "▫", "‣"}

// blocks renders the block children of n, separating them with blank lines
// unless tight is requested by the caller via a list.
func (r *renderer) blocks(n ast.Node, width, depth int) []string {
	var out []string
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = appendBlock(out, r.block(c, width, depth))
	}
	return out
}

func (r *renderer) block(n ast.Node, width, depth int) []string {
	switch n := n.(type) {
	case *ast.Heading:
		st := style{tok: "text-strong", bold: true}
		switch n.Level {
		case 1:
			st.under = true
		case 5, 6:
			st.tok, st.italic = "text-base", true
		case 4:
			st.tok = "text-base"
		}
		return r.wrapRuns(r.inlines(n, st), width, st)
	case *ast.Paragraph, *ast.TextBlock:
		return r.wrapRuns(r.inlines(n, style{}), width, style{})
	case *ast.List:
		return r.list(n, width, depth)
	case *ast.Blockquote:
		inner := r.blocks(n, max(width-2, 1), depth)
		bar := r.pt.paint(style{tok: "border-weak-base"}, "│ ")
		for i := range inner {
			inner[i] = bar + inner[i]
		}
		return inner
	case *ast.FencedCodeBlock:
		return r.code(n, string(n.Language(r.src)), width)
	case *ast.CodeBlock:
		return r.code(n, "", width)
	case *ast.ThematicBreak:
		return []string{r.pt.paint(style{tok: "border-weak-base"}, strings.Repeat("─", width))}
	case *east.Table:
		return r.table(n, width)
	case *ast.HTMLBlock:
		var raw bytes.Buffer
		for i := 0; i < n.Lines().Len(); i++ {
			s := n.Lines().At(i)
			raw.Write(s.Value(r.src))
		}
		var out []string
		for _, l := range render.Wrap(strings.TrimRight(raw.String(), "\n"), width) {
			out = append(out, r.pt.paint(style{tok: "text-weak"}, l))
		}
		return out
	}
	// Unknown container: render its children.
	if n.HasChildren() {
		return r.blocks(n, width, depth)
	}
	return nil
}

func (r *renderer) list(l *ast.List, width, depth int) []string {
	var out []string
	num := l.Start
	if num == 0 && l.IsOrdered() {
		num = 0
	}
	for item := l.FirstChild(); item != nil; item = item.NextSibling() {
		marker := bullets[depth%len(bullets)] + " "
		if l.IsOrdered() {
			marker = strconv.Itoa(num) + string(l.Marker) + " "
			num++
		}
		mw := render.Width(marker)
		inner := r.itemBlocks(item, max(width-mw, 1), depth+1, l.IsTight)
		if len(inner) == 0 {
			inner = []string{""}
		}
		pad := strings.Repeat(" ", mw)
		mk := r.pt.paint(style{tok: "text-weak"}, marker)
		var lines []string
		for i, ln := range inner {
			if i == 0 {
				lines = append(lines, mk+ln)
			} else if ln == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, pad+ln)
			}
		}
		if len(out) > 0 && !l.IsTight {
			out = append(out, "")
		}
		out = append(out, lines...)
	}
	return out
}

// itemBlocks renders list item children; tight items join blocks without blank lines.
func (r *renderer) itemBlocks(item ast.Node, width, depth int, tight bool) []string {
	if !tight {
		return r.blocks(item, width, depth)
	}
	var out []string
	for c := item.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, r.block(c, width, depth)...)
	}
	return out
}

func (r *renderer) code(n ast.Node, lang string, width int) []string {
	var b bytes.Buffer
	for i := 0; i < n.Lines().Len(); i++ {
		s := n.Lines().At(i)
		b.Write(s.Value(r.src))
	}
	if l := strings.ToLower(strings.TrimSpace(lang)); l != "" {
		if f := strings.Fields(l); len(f) > 0 {
			if lines, ok := codeBlockHook(f[0], strings.TrimSuffix(b.String(), "\n"), width, r.pt.p, r.open); ok {
				return lines
			}
		}
	}
	var out []string
	if l := strings.TrimSpace(lang); l != "" {
		out = append(out, r.pt.paint(style{tok: "text-weaker", faint: true}, "  "+l))
	}
	for _, ln := range highlightCode(b.String(), lang) {
		for _, piece := range chunkRuns(ln, max(width-2, 1)) {
			out = append(out, "  "+r.pt.line(piece))
		}
	}
	return out
}

// chunkRuns hard-wraps one code line at width cells.
func chunkRuns(ln []run, width int) [][]run {
	var (
		lines [][]run
		cur   []run
		curW  int
	)
	for _, rn := range ln {
		var sb strings.Builder
		for _, c := range rn.text {
			cw := render.Width(string(c))
			if curW+cw > width && curW > 0 {
				if sb.Len() > 0 {
					cur = append(cur, run{text: sb.String(), st: rn.st})
					sb.Reset()
				}
				lines = append(lines, cur)
				cur, curW = nil, 0
			}
			sb.WriteRune(c)
			curW += cw
		}
		if sb.Len() > 0 {
			cur = append(cur, run{text: sb.String(), st: rn.st})
		}
	}
	return append(lines, cur)
}

// inlines flattens the inline children of n into styled runs.
func (r *renderer) inlines(n ast.Node, base style) []run {
	var out []run
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, r.inline(c, base)...)
	}
	return out
}

func (r *renderer) inline(n ast.Node, st style) []run {
	switch n := n.(type) {
	case *ast.Text:
		out := []run{{text: string(n.Segment.Value(r.src)), st: st}}
		if n.HardLineBreak() {
			out = append(out, run{brk: true})
		} else if n.SoftLineBreak() {
			out = append(out, run{text: " ", st: st})
		}
		return out
	case *ast.String:
		return []run{{text: string(n.Value), st: st}}
	case *ast.Emphasis:
		s := st
		if n.Level >= 2 {
			s.bold = true
		} else {
			s.italic = true
		}
		return r.inlines(n, s)
	case *east.Strikethrough:
		s := st
		s.strike = true
		return r.inlines(n, s)
	case *ast.CodeSpan:
		var b bytes.Buffer
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				b.Write(t.Segment.Value(r.src))
			}
		}
		s := st
		s.tok = "syntax-constant"
		txt := strings.ReplaceAll(b.String(), "\n", " ")
		if r.pt.p.NoColor {
			txt = "`" + txt + "`"
		}
		return []run{{text: txt, st: s, code: true}}
	case *ast.Link:
		s := st
		s.tok, s.under = "primary", true
		out := r.inlines(n, s)
		url := string(n.Destination)
		if url != "" && plain(out) != url {
			out = append(out, run{text: " (" + url + ")", st: style{tok: "text-weak"}})
		}
		return out
	case *ast.AutoLink:
		s := st
		s.tok, s.under = "primary", true
		return []run{{text: string(n.URL(r.src)), st: s}}
	case *ast.Image:
		alt := plain(r.inlines(n, st))
		return []run{{text: "[image: " + alt + "]", st: style{tok: "text-weak"}}}
	case *ast.RawHTML:
		var b bytes.Buffer
		for i := 0; i < n.Segments.Len(); i++ {
			s := n.Segments.At(i)
			b.Write(s.Value(r.src))
		}
		return []run{{text: b.String(), st: style{tok: "text-weak"}}}
	}
	return r.inlines(n, st)
}

func plain(rs []run) string {
	var b strings.Builder
	for _, x := range rs {
		b.WriteString(x.text)
	}
	return b.String()
}

// wrapRuns fills runs into lines of at most width cells, keeping each run's
// style on every line it spans.
func (r *renderer) wrapRuns(rs []run, width int, _ style) []string {
	rs = applyInline(rs, width, r.pt.p)
	var (
		lines  [][]run
		cur    []run
		curW   int
		pendSp *run
	)
	flush := func() {
		lines = append(lines, cur)
		cur, curW, pendSp = nil, 0, nil
	}
	put := func(text string, st style) {
		w := render.Width(text)
		sp := 0
		if pendSp != nil && curW > 0 {
			sp = 1
		}
		if curW+sp+w > width && curW > 0 {
			flush()
			sp = 0
		}
		if sp == 1 {
			cur = append(cur, run{text: " ", st: pendSp.st})
			curW++
		}
		pendSp = nil
		if w <= width {
			cur = append(cur, run{text: text, st: st})
			curW += w
			return
		}
		for _, piece := range render.Wrap(text, width) {
			if curW > 0 {
				flush()
			}
			cur = append(cur, run{text: piece, st: st})
			curW = render.Width(piece)
		}
	}
	// fillWord breaks a word wider than the line: it starts on a new line and
	// fills every line to the edge across the runs of the word.
	fillWord := func(ws []run) {
		if curW > 0 {
			flush()
		}
		pendSp = nil
		for _, c := range ws {
			for text := c.text; text != ""; {
				if curW >= width {
					flush()
				}
				first := render.Wrap(text, width-curW)[0]
				if first == "" || !strings.HasPrefix(text, first) {
					if curW > 0 {
						flush()
						continue
					}
					_, n := utf8.DecodeRuneInString(text)
					first = text[:n] // a cluster wider than the line
				}
				cur = append(cur, run{text: first, st: c.st})
				curW += render.Width(first)
				text = text[len(first):]
			}
		}
	}
	// A word can span several runs (the text of an address is split at every
	// underscore). The runs of one word stay on one line when the word fits
	// the width, so a line break falls at a space and not inside a word.
	var word []run
	wordW := 0
	placeWord := func() {
		if len(word) == 0 {
			return
		}
		if wordW <= width && curW > 0 {
			sp := 0
			if pendSp != nil {
				sp = 1
			}
			if curW+sp+wordW > width {
				flush()
			}
		}
		if wordW <= width {
			for _, c := range word {
				put(c.text, c.st)
			}
		} else {
			fillWord(word)
		}
		word, wordW = nil, 0
	}
	for _, x := range rs {
		if x.brk {
			placeWord()
			flush()
			continue
		}
		i := 0
		t := x.text
		for i < len(t) {
			j := i
			isSp := t[i] == ' ' || t[i] == '\t'
			for j < len(t) && (t[j] == ' ' || t[j] == '\t') == isSp {
				j++
			}
			if isSp {
				placeWord()
				sp := run{text: " ", st: x.st}
				pendSp = &sp
			} else {
				word = append(word, run{text: t[i:j], st: x.st})
				wordW += render.Width(t[i:j])
			}
			i = j
		}
	}
	placeWord()
	if len(cur) > 0 || len(lines) == 0 {
		flush()
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = r.pt.line(l)
	}
	return out
}

// table renders a GFM table with box-drawing rules, wrapping cells so the
// whole table fits width.
func (r *renderer) table(t *east.Table, width int) []string {
	type cell struct{ runs []run }
	var rows [][]cell
	var header []bool
	for rn := t.FirstChild(); rn != nil; rn = rn.NextSibling() {
		var row []cell
		_, isHead := rn.(*east.TableHeader)
		for c := rn.FirstChild(); c != nil; c = c.NextSibling() {
			st := style{}
			if isHead {
				st = style{tok: "text-strong", bold: true}
			}
			row = append(row, cell{r.inlines(c, st)})
		}
		rows = append(rows, row)
		header = append(header, isHead)
	}
	ncol := len(t.Alignments)
	for _, row := range rows {
		ncol = max(ncol, len(row))
	}
	if ncol == 0 {
		return nil
	}
	nat := make([]int, ncol)
	for _, row := range rows {
		for i, c := range row {
			nat[i] = max(nat[i], render.Width(plain(c.runs)), 1)
		}
	}
	avail := width - (3*ncol + 1)
	cw := append([]int(nil), nat...)
	if avail < ncol {
		avail = ncol
	}
	for sum(cw) > avail {
		wi := 0
		for i := range cw {
			if cw[i] > cw[wi] {
				wi = i
			}
		}
		if cw[wi] <= 1 {
			break
		}
		cw[wi]--
	}
	rule := func(l, m, rt string) string {
		parts := make([]string, ncol)
		for i, w := range cw {
			parts[i] = strings.Repeat("─", w+2)
		}
		return r.pt.paint(style{tok: "border-weak-base"}, l+strings.Join(parts, m)+rt)
	}
	bar := r.pt.paint(style{tok: "border-weak-base"}, "│")
	out := []string{rule("┌", "┬", "┐")}
	for ri, row := range rows {
		cells := make([][]string, ncol)
		h := 1
		for i := 0; i < ncol; i++ {
			var rs []run
			if i < len(row) {
				rs = row[i].runs
			}
			cells[i] = r.wrapRuns(rs, cw[i], style{})
			h = max(h, len(cells[i]))
		}
		for k := 0; k < h; k++ {
			var b strings.Builder
			b.WriteString(bar)
			for i := 0; i < ncol; i++ {
				s := ""
				if k < len(cells[i]) {
					s = cells[i][k]
				}
				pad := cw[i] - render.Width(s)
				b.WriteString(" " + s + strings.Repeat(" ", max(pad, 0)) + " " + bar)
			}
			out = append(out, b.String())
		}
		if header[ri] {
			out = append(out, rule("├", "┼", "┤"))
		}
	}
	return append(out, rule("└", "┴", "┘"))
}

func sum(v []int) int {
	t := 0
	for _, x := range v {
		t += x
	}
	return t
}

// ---- block splitting and streaming ----

func isListLine(l string) bool {
	t := strings.TrimLeft(l, " ")
	if len(l)-len(t) > 3 || t == "" {
		return false
	}
	if (t[0] == '-' || t[0] == '*' || t[0] == '+') && (len(t) == 1 || t[1] == ' ' || t[1] == '\t') {
		return true
	}
	i := 0
	for i < len(t) && i < 9 && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	return i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')') && (i+1 == len(t) || t[i+1] == ' ')
}

// fenceOpen returns the fence character and length when l opens a fence.
func fenceOpen(l string) (byte, int) {
	t := strings.TrimLeft(l, " ")
	if t == "" || (t[0] != '`' && t[0] != '~') {
		return 0, 0
	}
	n := 0
	for n < len(t) && t[n] == t[0] {
		n++
	}
	if n < 3 || (t[0] == '`' && strings.ContainsRune(t[n:], '`')) {
		return 0, 0
	}
	return t[0], n
}

func fenceClose(l string, ch byte, n int) bool {
	t := strings.TrimSpace(l)
	if len(t) < n {
		return false
	}
	for i := 0; i < len(t); i++ {
		if t[i] != ch {
			return false
		}
	}
	return true
}

// splitBlocks partitions text into top-level blocks. The blocks concatenate to
// exactly text; each block keeps its trailing blank lines. Blank lines inside
// a fence, and inside a list that continues, do not split.
func splitBlocks(text string) []string {
	if text == "" {
		return nil
	}
	var (
		blocks  []string
		start   int
		pos     int
		inFence bool
		fch     byte
		fn      int
		isList  bool
		blank   bool
		first   = true
	)
	for pos < len(text) {
		end := strings.IndexByte(text[pos:], '\n')
		next := len(text)
		line := text[pos:]
		if end >= 0 {
			next = pos + end + 1
			line = text[pos : pos+end]
		}
		line = strings.TrimRight(line, "\r")
		switch {
		case inFence:
			if fenceClose(line, fch, fn) {
				inFence = false
			}
		case strings.TrimSpace(line) == "":
			blank = true
		default:
			if blank || first {
				cont := !first && isList && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t") || isListLine(line))
				if !cont && !first {
					blocks = append(blocks, text[start:pos])
					start = pos
				}
				if !cont {
					isList = isListLine(line)
				}
				blank, first = false, false
			}
			if c, n := fenceOpen(line); n > 0 {
				inFence, fch, fn = true, c, n
			}
		}
		pos = next
	}
	return append(blocks, text[start:])
}

// healTail closes inline code and strong markers left open by a partially
// streamed block, so the rendered tail does not flicker between forms.
func healTail(block string) string {
	if ch, _ := openFence(block); ch != 0 {
		return block
	}
	body := strings.TrimRight(block, "\n")
	if strings.Count(body, "`")%2 == 1 {
		return body + "`"
	}
	if strings.Count(body, "**")%2 == 1 {
		return body + "**"
	}
	return block
}

// openFence reports whether block ends inside an unclosed fence.
func openFence(block string) (byte, int) {
	var ch byte
	var n int
	for _, l := range strings.Split(block, "\n") {
		if ch != 0 {
			if fenceClose(l, ch, n) {
				ch, n = 0, 0
			}
			continue
		}
		ch, n = fenceOpen(l)
	}
	return ch, n
}

// unsettled is the number of trailing blocks that may still change or merge.
const unsettled = 2

type cached struct {
	text  string
	lines []string
}

// MarkdownStream renders growing text while parsing only the trailing
// unsettled blocks. Settled blocks keep their rendered lines.
type MarkdownStream struct {
	// Streaming heals unclosed inline markers in the last block.
	Streaming bool

	pt      painter
	width   int
	prev    string
	settled []cached
	chars   int
	// Parsed counts blocks parsed since creation; tests use it to check
	// that settled blocks are not parsed again.
	Parsed int
}

// NewMarkdownStream returns a stream for one terminal profile.
func NewMarkdownStream(p theme.Profile) *MarkdownStream {
	return &MarkdownStream{pt: painter{p: p}, Streaming: true}
}

// Render returns the lines for text at width. When text extends the previous
// text and the width is unchanged, only blocks after the settled prefix are
// parsed.
func (s *MarkdownStream) Render(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	if width != s.width || !strings.HasPrefix(text, s.prev) || s.prev == "" {
		s.settled, s.chars = nil, 0
	}
	s.width, s.prev = width, text
	tail := splitBlocks(text[s.chars:])
	var out []string
	for _, c := range s.settled {
		out = appendBlock(out, c.lines)
	}
	keep := max(len(tail)-unsettled, 0)
	for i, b := range tail {
		src := b
		if s.Streaming && i == len(tail)-1 {
			src = healTail(b)
		}
		s.Parsed++
		lines := renderBlockText(src, width, s.pt)
		out = appendBlock(out, lines)
		if i < keep {
			s.settled = append(s.settled, cached{b, lines})
			s.chars += len(b)
		}
	}
	return out
}

// Reset drops all cached blocks.
func (s *MarkdownStream) Reset() { s.prev, s.settled, s.chars = "", nil, 0 }
