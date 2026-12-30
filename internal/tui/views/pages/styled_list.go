package pages

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Styled lists of the Settings and Customize pages. The rows keep their plain
// text (tests and the selection read it); only the drawing changes: a check
// box glyph, the name in the strong text, badges and descriptions in the weak
// text, and settings values right-aligned in their tone.

// checkSegs turns a leading "[x] " or "[ ] " into a colored box glyph.
func checkSegs(text string) ([]seg, string) {
	switch {
	case strings.HasPrefix(text, "[x] "):
		return []seg{{text: "■ ", tok: "success"}}, text[4:]
	case strings.HasPrefix(text, "[ ] "):
		return []seg{{text: "□ ", tok: "text-weaker"}}, text[4:]
	}
	return nil, text
}

// valueSeg is the drawn value of a setting.
func valueSeg(v string) seg {
	switch v {
	case "on":
		return seg{text: "● On", tok: "success"}
	case "off":
		return seg{text: "○ Off", tok: "text-weaker"}
	case "(unset)":
		return seg{text: "Not set", tok: "text-weaker"}
	case "Off":
		return seg{text: "○ Off", tok: "text-weaker"}
	}
	return seg{text: v, tok: "primary"}
}

// styledSegs draws one row of a styled list in w cells. field marks a
// "Label: value" row of a settings page.
func styledSegs(l line, w int, field bool, cols [3]int) []seg {
	if l.Head {
		name, count := l.Text, ""
		if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
			name, count = name[:i], name[i+2:len(name)-1]
		}
		segs := []seg{{text: " " + name, tok: "text-strong", bold: true}}
		if count != "" {
			segs = append(segs, seg{text: "  " + count, tok: "text-weaker"})
		}
		if l.Tok != "" {
			segs = []seg{{text: " " + l.Text, tok: l.Tok}}
		}
		return segs
	}
	if l.Tok != "" {
		return []seg{{text: "   " + strings.TrimSpace(l.Text), tok: l.Tok}}
	}
	segs := []seg{{text: "   "}}
	box, rest := checkSegs(l.Text)
	segs = append(segs, box...)
	if box == nil && cols[2] == 1 {
		segs = append(segs, seg{text: "  "}) // line up with the rows that have a box
	}
	if field {
		if i := strings.Index(rest, ": "); i > 0 {
			label, val := rest[:i], rest[i+2:]
			vs := valueSeg(val)
			room := w - segsWidth(segs) - render.Width(vs.text) - 2
			label = render.Truncate(label, max(room-1, 1))
			segs = append(segs, seg{text: label, tok: "text-strong"})
			pad := max(room-render.Width(label), 1)
			return append(segs, seg{text: strings.Repeat(" ", pad)}, vs, seg{text: "  "})
		}
	}
	parts := strings.Split(rest, "  ")
	for i, p := range parts {
		if p == "" {
			continue
		}
		switch {
		case i == 0:
			segs = append(segs, seg{text: padRight(p, cols[0]), tok: "text-strong", bold: true})
		case strings.HasPrefix(p, "[") && strings.HasSuffix(p, "]"):
			segs = append(segs, seg{text: "  " + padRight(p[1:len(p)-1], cols[1]), tok: tokInfo})
		case p == "connected" || p == "enabled" || p == "loaded":
			segs = append(segs, seg{text: "  ● " + p, tok: "success"})
		case p == "failed" || p == "error":
			segs = append(segs, seg{text: "  ● " + p, tok: tokError})
		case p == "not connected" || p == "disabled" || p == "needs_auth":
			segs = append(segs, seg{text: "  ○ " + p, tok: "text-weaker"})
		default:
			segs = append(segs, seg{text: "  " + p, tok: tokWeak})
		}
	}
	return segs
}

// styledList draws rows into room screen rows of width w with the selection
// kept visible. It returns the drawn rows and the index of the first one.
func styledList(env app.Env, nc bool, rows []line, sel, w, room int, field bool) ([]string, int) {
	top := 0
	if sel >= room {
		top = sel - room + 1
	}
	// The names and the badges line up in columns over the whole list.
	var cols [3]int
	for _, r := range rows {
		if r.Head || r.Tok != "" {
			continue
		}
		box, rest := checkSegs(r.Text)
		if box != nil {
			cols[2] = 1
		}
		parts := strings.Split(rest, "  ")
		cols[0] = max(cols[0], min(render.Width(parts[0]), 28))
		if len(parts) > 1 && strings.HasPrefix(parts[1], "[") && strings.HasSuffix(parts[1], "]") {
			cols[1] = max(cols[1], min(render.Width(parts[1])-2, 14))
		}
	}
	var out []string
	for i := top; i < len(rows) && i < top+room; i++ {
		out = append(out, drawSegs(env, nc, styledSegs(rows[i], w, field, cols), w, i == sel && !rows[i].Head))
	}
	return out, top
}

// pageHeading is the title row and the weak description under it, then a
// rule, as on the restyled Findings page.
func pageHeading(env app.Env, nc bool, title, desc string, w int) []string {
	p := func(tok theme.Token, s string) string { return paint(env, nc, tok, s) }
	out := []string{render.Truncate(" "+render.Bold+p("text-strong", title)+render.Reset, w)}
	if desc != "" {
		out = append(out, " "+p(tokWeak, render.Truncate(desc, max(w-1, 1))))
	}
	return append(out, p("border-weak-base", strings.Repeat("─", max(w, 0))))
}

// pageFoot is the status rows, the note and the hint bar of a page.
func (b *base) pageFoot(env app.Env, w int, status []string, hint string) []string {
	nc := b.opts.NoColor
	var foot []string
	for _, st := range status {
		foot = append(foot, " "+paintFailure(env, nc, render.Truncate(st, max(w-1, 1))))
	}
	if b.note != "" {
		tok := theme.Token("success")
		if b.noteE {
			tok = tokError
		}
		foot = append(foot, " "+paint(env, nc, tok, render.Truncate(b.note, max(w-1, 1))))
	}
	return append(foot, hintBar(env, nc, hint, w))
}
