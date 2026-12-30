package composer

import "strings"

// DisplaySelection returns the selection as rune offsets [s, e) in the text
// of Display, where a chip is as wide as its short form. ok is false without
// a selection.
func (in *Input) DisplaySelection() (s, e int, ok bool) {
	if !in.Buffer.HasSelection() {
		return 0, 0, false
	}
	gs, ge := in.Buffer.Selection()
	pos := 0
	for i, g := range split(in.Buffer.Text()) {
		if i == gs {
			s = pos
		}
		if i == ge {
			return s, pos, true
		}
		pos += in.displayWidth(g)
	}
	return s, pos, true
}

func (in *Input) displayWidth(g string) int {
	if rs := []rune(g); len(rs) == 1 && isChipRune(rs[0]) {
		if c, ok := in.chips[rs[0]]; ok {
			return len([]rune(c.Display()))
		}
	}
	return len([]rune(g))
}

// SelectedExpanded is the selected text as a prompt carries it: paste chips
// become their full text and mention chips @name.
func (in *Input) SelectedExpanded() string {
	if !in.Buffer.HasSelection() {
		return ""
	}
	gs, ge := in.Buffer.Selection()
	var sb strings.Builder
	for i, g := range split(in.Buffer.Text()) {
		if i < gs || i >= ge {
			continue
		}
		if rs := []rune(g); len(rs) == 1 && isChipRune(rs[0]) {
			if c, ok := in.chips[rs[0]]; ok {
				switch c.Kind {
				case ChipPaste:
					sb.WriteString(c.Text)
				case ChipMention:
					sb.WriteString("@" + c.Label)
				}
				continue
			}
		}
		sb.WriteString(g)
	}
	return sb.String()
}
