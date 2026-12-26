package timeline

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// SplitDiffMinWidth is the terminal width from which diffs render split.
const SplitDiffMinWidth = 120

// DiffKind classifies one diff line.
type DiffKind int

// Diff line kinds.
const (
	DiffContext DiffKind = iota
	DiffAdd
	DiffDelete
	DiffHunk // hunk header, "@@ ... @@"
)

// DiffLine is one parsed line of a unified diff. Old and New are 1-based line
// numbers, 0 when the line has none on that side.
type DiffLine struct {
	Kind     DiffKind
	Old, New int
	Text     string
}

// ParseDiff parses the unified diff text the Core sends in a file change patch.
// File headers (---, +++, diff, index) before the first hunk are skipped.
func ParseDiff(patch string) []DiffLine {
	var out []DiffLine
	oldN, newN := 0, 0
	inHunk := false
	for _, raw := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		raw = strings.ReplaceAll(raw, "\t", "    ")
		if strings.HasPrefix(raw, "@@") {
			o, n := parseHunkStart(raw)
			oldN, newN, inHunk = o, n, true
			out = append(out, DiffLine{Kind: DiffHunk, Text: raw})
			continue
		}
		if !inHunk || raw == "" {
			continue
		}
		switch raw[0] {
		case '+':
			out = append(out, DiffLine{Kind: DiffAdd, New: newN, Text: raw[1:]})
			newN++
		case '-':
			out = append(out, DiffLine{Kind: DiffDelete, Old: oldN, Text: raw[1:]})
			oldN++
		case '\\':
			// "\ No newline at end of file"
		default:
			out = append(out, DiffLine{Kind: DiffContext, Old: oldN, New: newN, Text: strings.TrimPrefix(raw, " ")})
			oldN++
			newN++
		}
	}
	return out
}

// parseHunkStart reads the old and new start lines of "@@ -a,b +c,d @@".
func parseHunkStart(h string) (int, int) {
	var o, n int
	for _, f := range strings.Fields(h) {
		if len(f) < 2 {
			continue
		}
		num := f[1:]
		if i := strings.IndexByte(num, ','); i >= 0 {
			num = num[:i]
		}
		v, err := strconv.Atoi(num)
		if err != nil {
			continue
		}
		switch f[0] {
		case '-':
			o = v
		case '+':
			n = v
		}
	}
	return o, n
}

// IsSplitDiff reports whether a diff renders split at this width. The layout
// depends on width only.
func IsSplitDiff(width int) bool { return width >= SplitDiffMinWidth }

// RenderDiff renders a unified diff patch as lines no wider than width. It is
// split at width >= 120 and unified below.
func RenderDiff(patch string, width int, p theme.Profile) []string {
	return RenderDiffWrap(patch, width, false, p)
}

// RenderDiffWrap is RenderDiff with the diff_wrap preference (Requirement
// 21.123). With wrap a line wider than its column continues on the next rows;
// without it the line is cut with an ellipsis, as RenderDiff does.
func RenderDiffWrap(patch string, width int, wrap bool, p theme.Profile) []string {
	if width < 1 {
		return nil
	}
	rows, _ := layoutDiff(ParseDiff(patch), width, IsSplitDiff(width), wrap, p)
	return rows
}

func numWidth(lines []DiffLine) int {
	m := 0
	for _, l := range lines {
		m = max(m, l.Old, l.New)
	}
	return len(strconv.Itoa(m))
}

func num(n, w int) string {
	if n == 0 {
		return strings.Repeat(" ", w)
	}
	s := strconv.Itoa(n)
	return strings.Repeat(" ", w-len(s)) + s
}

// fit truncates or pads s to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if render.Width(s) > w {
		s = render.Truncate(s, w)
	}
	if pad := w - render.Width(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// paint styles marker+text for a line kind. Under NO_COLOR Profile.Paint adds
// the marker symbol itself, so the marker is only added in color mode.
func paint(p theme.Profile, k DiffKind, text string) string {
	switch k {
	case DiffAdd:
		if p.NoColor {
			return p.Paint(theme.RoleDiffAdd, text)
		}
		return p.Paint(theme.RoleDiffAdd, "+"+text)
	case DiffDelete:
		if p.NoColor {
			return p.Paint(theme.RoleDiffDelete, text)
		}
		return p.Paint(theme.RoleDiffDelete, "-"+text)
	}
	return " " + text
}

// layoutDiff lays the lines out in the unified or the split layout. It returns
// the rows and the row index of every hunk header.
func layoutDiff(lines []DiffLine, width int, split, wrap bool, p theme.Profile) (rows []string, hunks []int) {
	if split {
		return renderSplit(lines, width, wrap, p)
	}
	return renderUnified(lines, width, wrap, p)
}

// paintMore styles a continuation row of a wrapped add or delete line: the
// marker cell stays blank, so the sign is not repeated, and the row keeps the
// color of the line (under NO_COLOR, its attribute). Context rows take no style.
func paintMore(p theme.Profile, k DiffKind, text string) string {
	var role theme.Role
	switch k {
	case DiffAdd:
		role = theme.RoleDiffAdd
	case DiffDelete:
		role = theme.RoleDiffDelete
	default:
		return " " + text
	}
	if p.NoColor {
		attrs, _ := theme.Attrs(role)
		codes := make([]string, len(attrs))
		for i, a := range attrs {
			codes[i] = strconv.Itoa(a)
		}
		return "\x1b[" + strings.Join(codes, ";") + "m " + text + "\x1b[0m"
	}
	return p.Paint(role, " "+text)
}

// bodyRows cuts the text of a line to rows of w cells: one cut row, or with
// wrap every piece of the text. The first row carries the sign, later ones do not.
func bodyRows(p theme.Profile, k DiffKind, text string, w int, wrap bool) []string {
	extra := boolInt(p.NoColor && (k == DiffAdd || k == DiffDelete))
	w = max(w-extra, 1)
	if !wrap {
		return []string{paint(p, k, fit(text, w))}
	}
	pieces := render.Chunks(text, w)
	out := make([]string, len(pieces))
	for i, c := range pieces {
		if i == 0 {
			out[i] = paint(p, k, fit(c, w))
		} else {
			out[i] = paintMore(p, k, fit(c, w))
		}
	}
	return out
}

func renderUnified(lines []DiffLine, width int, wrap bool, p theme.Profile) (out []string, hunks []int) {
	nw := numWidth(lines)
	// number columns: old, space, new, space, marker
	gutter := nw*2 + 2
	bodyW := max(width-gutter-1, 1)
	blank := strings.Repeat(" ", gutter)
	for _, l := range lines {
		if l.Kind == DiffHunk {
			hunks = append(hunks, len(out))
			out = append(out, fit(l.Text, width))
			continue
		}
		pre := num(l.Old, nw) + " " + num(l.New, nw) + " "
		w := bodyW
		if width <= gutter {
			pre, blank = "", ""
			w = max(width-1, 1)
		}
		for i, b := range bodyRows(p, l.Kind, l.Text, w, wrap) {
			if i == 0 {
				out = append(out, pre+b)
			} else {
				out = append(out, blank+b)
			}
		}
	}
	return out, hunks
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func renderSplit(lines []DiffLine, width int, wrap bool, p theme.Profile) (out []string, hunks []int) {
	nw := numWidth(lines)
	colW := (width - 3) / 2 // two columns and " │ " between
	bodyW := max(colW-nw-2, 1)
	empty := strings.Repeat(" ", colW)
	cell := func(l *DiffLine, side DiffKind) []string {
		if l == nil {
			return []string{empty}
		}
		n := l.Old
		if side == DiffAdd {
			n = l.New
		}
		body := bodyRows(p, l.Kind, l.Text, bodyW, wrap)
		for i, b := range body {
			if i == 0 {
				body[i] = num(n, nw) + " " + b
			} else {
				body[i] = strings.Repeat(" ", nw) + " " + b
			}
		}
		return body
	}
	pair := func(left, right []string) {
		for k := 0; k < max(len(left), len(right)); k++ {
			l, r := empty, empty
			if k < len(left) {
				l = left[k]
			}
			if k < len(right) {
				r = right[k]
			}
			out = append(out, l+" │ "+r)
		}
	}
	for i := 0; i < len(lines); {
		l := lines[i]
		if l.Kind == DiffHunk {
			hunks = append(hunks, len(out))
			out = append(out, fit(l.Text, width))
			i++
			continue
		}
		if l.Kind == DiffContext {
			pair(cell(&l, DiffDelete), cell(&l, DiffAdd))
			i++
			continue
		}
		// a change block: pair deletions with additions row by row
		var dels, adds []DiffLine
		for i < len(lines) && lines[i].Kind == DiffDelete {
			dels = append(dels, lines[i])
			i++
		}
		for i < len(lines) && lines[i].Kind == DiffAdd {
			adds = append(adds, lines[i])
			i++
		}
		for k := 0; k < max(len(dels), len(adds)); k++ {
			var d, a *DiffLine
			if k < len(dels) {
				d = &dels[k]
			}
			if k < len(adds) {
				a = &adds[k]
			}
			pair(cell(d, DiffDelete), cell(a, DiffAdd))
		}
	}
	return out, hunks
}
