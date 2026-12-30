package timeline

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// mathToken is the token of an inline formula.
const mathToken = "text-strong"

// mathMatch is one inline formula found in a text: the byte range [start, end)
// of the source with its delimiters, and the linearized formula.
type mathMatch struct {
	start, end int
	text       string
}

// findInlineMath finds the formulas written between single dollar signs or
// between \( and \) in t. A dollar sign opens a formula only when no space
// follows it, and closes it only when no space precedes it and no digit
// follows it, so prices such as "$5 and $10" stay text. A formula that
// LinearizeMath cannot convert stays text.
func findInlineMath(t string) []mathMatch {
	if !strings.ContainsAny(t, "$\\") {
		return nil
	}
	var out []mathMatch
	for i := 0; i < len(t); {
		switch {
		case t[i] == '\\' && i+1 < len(t) && t[i+1] == '(':
			j := strings.Index(t[i+2:], `\)`)
			if j < 0 {
				i += 2
				continue
			}
			j += i + 2
			if f, ok := LinearizeMath(t[i+2 : j]); ok {
				out = append(out, mathMatch{i, j + 2, f})
				i = j + 2
			} else {
				i += 2
			}
		case t[i] == '\\' && i+1 < len(t):
			i += 2 // an escaped character, such as \$
		case t[i] == '$':
			if i+1 >= len(t) || t[i+1] == '$' {
				i += 2
				continue
			}
			if r, _ := utf8.DecodeRuneInString(t[i+1:]); unicode.IsSpace(r) {
				i++
				continue
			}
			j := closingDollar(t, i+1)
			if j < 0 {
				i++
				continue
			}
			if f, ok := LinearizeMath(t[i+1 : j]); ok {
				out = append(out, mathMatch{i, j + 1, f})
				i = j + 1
			} else {
				i++
			}
		default:
			i++
		}
	}
	return out
}

// closingDollar returns the index of the dollar sign that closes a formula
// whose text starts at from, or -1.
func closingDollar(t string, from int) int {
	for j := from; j < len(t); j++ {
		switch t[j] {
		case '\\':
			j++
		case '$':
			if j == from {
				return -1
			}
			if r, _ := utf8.DecodeLastRuneInString(t[:j]); unicode.IsSpace(r) {
				return -1
			}
			if j+1 < len(t) && (t[j+1] == '$' || (t[j+1] >= '0' && t[j+1] <= '9')) {
				return -1
			}
			return j
		}
	}
	return -1
}

// mathInlineHook is the InlineHook that draws inline math in one row.
// Goldmark splits a text at characters such as `_` and `*`, so the hook
// looks for a formula over each run of adjacent plain spans.
func mathInlineHook(_ InlineCtx, spans []InlineSpan) []InlineSpan {
	var out []InlineSpan
	changed := false
	for i := 0; i < len(spans); {
		if spans[i].Code || spans[i].Break {
			out = append(out, spans[i])
			i++
			continue
		}
		j := i
		for j < len(spans) && !spans[j].Code && !spans[j].Break {
			j++
		}
		group := spans[i:j]
		var b strings.Builder
		starts := make([]int, len(group)+1)
		for k, s := range group {
			starts[k] = b.Len()
			b.WriteString(s.Text)
		}
		starts[len(group)] = b.Len()
		ms := findInlineMath(b.String())
		if len(ms) == 0 {
			out = append(out, group...)
		} else {
			changed = true
			out = append(out, rewriteMath(group, starts, ms)...)
		}
		i = j
	}
	if !changed {
		return spans
	}
	return out
}

// rewriteMath copies the spans of a group, replacing each match by one span
// with the style of the span in which the formula starts.
func rewriteMath(group []InlineSpan, starts []int, ms []mathMatch) []InlineSpan {
	var out []InlineSpan
	emit := func(a, b int) {
		for k, s := range group {
			lo, hi := max(a, starts[k]), min(b, starts[k+1])
			if lo >= hi {
				continue
			}
			s.Text = s.Text[lo-starts[k] : hi-starts[k]]
			out = append(out, s)
		}
	}
	at := func(pos int) InlineSpan {
		for k := range group {
			if pos < starts[k+1] {
				return group[k]
			}
		}
		return group[len(group)-1]
	}
	pos := 0
	for _, m := range ms {
		emit(pos, m.start)
		s := at(m.start)
		s.Text, s.Token, s.Underline = m.text, mathToken, false
		out = append(out, s)
		pos = m.end
	}
	emit(pos, starts[len(group)])
	return out
}
