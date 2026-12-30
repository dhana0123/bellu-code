package composerui

// SelectedLine draws one plain composer line with the selection [s, e) in
// reverse video. off is the rune offset of the line in the whole text and w
// the width to clip to.
func SelectedLine(l string, off, s, e, w int) string {
	rs := []rune(l)
	if len(rs) > w {
		rs = rs[:w]
	}
	a := min(max(s-off, 0), len(rs))
	b := min(max(e-off, 0), len(rs))
	if a >= b {
		// An empty line inside the selection shows one selected cell.
		if len(rs) == 0 && s <= off && off < e {
			return "\x1b[7m \x1b[0m"
		}
		return string(rs)
	}
	return string(rs[:a]) + "\x1b[7m" + string(rs[a:b]) + "\x1b[0m" + string(rs[b:])
}

// LineOffsets is the rune offset of each line of lines in the joined text.
func LineOffsets(lines []string) []int {
	out := make([]int, len(lines))
	off := 0
	for i, l := range lines {
		out[i] = off
		off += len([]rune(l)) + 1
	}
	return out
}
