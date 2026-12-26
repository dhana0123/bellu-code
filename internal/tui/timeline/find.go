package timeline

import "unicode"

// Match is one occurrence of a find query. Row indexes the rows slice given to
// FindMatches; Line is the line of the row text (split at newlines); Start and
// End are rune offsets in that line, End exclusive. A match never spans lines
// or rows.
type Match struct {
	Row   int
	Line  int
	Start int
	End   int
}

// RowText returns the plain text find searches in a row: its own text, or the
// text of its children for an activity row.
func RowText(r Row) string {
	if len(r.Children) == 0 {
		return r.Text
	}
	s := ""
	for i, c := range r.Children {
		if t := RowText(c); t != "" {
			if i > 0 && s != "" {
				s += "\n"
			}
			s += t
		}
	}
	return s
}

// FindMatches returns every case-insensitive, non-overlapping occurrence of
// query in the row texts, in document order. An empty query has no match.
func FindMatches(rows []Row, query string) []Match {
	q := foldRunes(query)
	if len(q) == 0 {
		return nil
	}
	var out []Match
	for i, r := range rows {
		for _, m := range FindInText(RowText(r), query) {
			m.Row = i
			out = append(out, m)
		}
	}
	return out
}

// FindInText returns the matches of query in text, with Row set to 0.
func FindInText(text, query string) []Match {
	q := foldRunes(query)
	if len(q) == 0 {
		return nil
	}
	var out []Match
	line := 0
	cur := []rune{}
	flush := func() {
		for _, s := range FindInLine(string(cur), query) {
			out = append(out, Match{Line: line, Start: s[0], End: s[1]})
		}
	}
	for _, r := range text {
		if r == '\n' {
			flush()
			line++
			cur = cur[:0]
			continue
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

// FindInLine returns the [start, end) rune ranges of the case-insensitive,
// non-overlapping occurrences of query in one line.
func FindInLine(line, query string) [][2]int {
	q := foldRunes(query)
	if len(q) == 0 {
		return nil
	}
	l := foldRunes(line)
	var out [][2]int
	for i := 0; i+len(q) <= len(l); {
		if equalRunes(l[i:i+len(q)], q) {
			out = append(out, [2]int{i, i + len(q)})
			i += len(q)
			continue
		}
		i++
	}
	return out
}

// foldRunes lower-cases rune by rune, so offsets in the result are offsets in
// the input.
func foldRunes(s string) []rune {
	r := []rune(s)
	for i, c := range r {
		r[i] = unicode.ToLower(c)
	}
	return r
}

func equalRunes(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Anchor is a user message in the Timeline: the index and id of its row.
type Anchor struct {
	Row int
	ID  string
}

// UserAnchors lists the user-message rows in order.
func UserAnchors(rows []Row) []Anchor {
	var out []Anchor
	for i, r := range rows {
		if r.Kind == RowUser {
			out = append(out, Anchor{Row: i, ID: r.ID})
		}
	}
	return out
}

// NextUser returns the first user anchor after row index first.
func NextUser(anchors []Anchor, first int) (Anchor, bool) {
	for _, a := range anchors {
		if a.Row > first {
			return a, true
		}
	}
	return Anchor{}, false
}

// PrevUser returns the last user anchor before row index first.
func PrevUser(anchors []Anchor, first int) (Anchor, bool) {
	for i := len(anchors) - 1; i >= 0; i-- {
		if anchors[i].Row < first {
			return anchors[i], true
		}
	}
	return Anchor{}, false
}

// WrapIndex returns cur+dir wrapped into [0, n). It returns 0 when n is 0.
func WrapIndex(cur, dir, n int) int {
	if n <= 0 {
		return 0
	}
	return ((cur+dir)%n + n) % n
}
