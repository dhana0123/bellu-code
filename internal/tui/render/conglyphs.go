package render

import (
	"strings"
	"unicode/utf8"
)

// The classic Windows console (conhost, the console of cmd.exe and PowerShell)
// draws an empty box for every character its font and font fallback lack. The
// characters below are the ones it was seen to draw: every non-ASCII TUI
// character was written through the TUI's output path in conhost and
// screenshotted (the windows-shots CI workflow, tools/glyphcheck -page).

// consoleRanges are the code point ranges conhost draws.
var consoleRanges = [][2]rune{
	{0x00A0, 0x017F}, // Latin-1 and Latin Extended-A
	{0x0391, 0x03C9}, // Greek
	{0x2010, 0x2022}, // dashes, quotes, bullet
	{0x2024, 0x2027}, // ellipsis (U+2023 ‣ is drawn as a box)
	{0x2030, 0x203A},
	{0x2070, 0x208E}, // superscript and subscript digits
	{0x2090, 0x2093},
	{0x2190, 0x2195}, // arrows
	{0x2500, 0x2570}, // box drawing
	{0x2590, 0x2593}, // right half block and shades
	{0x2800, 0x28FF}, // braille (spinner)
}

// consoleRunes are the single code points outside consoleRanges that conhost draws.
var consoleRunes = map[rune]bool{
	'ℓ': true, '⇒': true, '⇔': true, '∀': true, '∂': true, '∇': true, '∏': true, '∑': true, '−': true,
	'∙': true, '√': true, '∞': true, '∧': true, '∨': true, '∩': true, '∪': true, '∫': true,
	'∴': true, '∵': true, '≈': true, '≠': true, '≡': true, '≤': true, '≥': true, '⊥': true, '⌂': true,
	'▀': true, '▄': true, '█': true, '▌': true, '■': true, '□': true, '▪': true, '▫': true,
	'▲': true, '△': true, '▴': true, '►': true, '▼': true, '▾': true, '◄': true,
	'◆': true, '◇': true, '○': true, '◌': true, '◎': true, '●': true, '◦': true,
	'☁': true, '☰': true, '☺': true, '♦': true, '⚙': true, '✓': true, '✕': true, '✗': true, '✦': true, '✱': true,
	'⏱': true, '€': true, '™': true,
}

// consoleSubst gives a one-cell replacement conhost draws for a character it does not.
var consoleSubst = map[rune]string{
	// Bars and blocks: the composer caret, the tab and message bars.
	'▏': "│", '▎': "▌", '▍': "▌", '▕': "│", '▁': "_", '▂': "▄", '▃': "▄", '▅': "▄", '▆': "▄", '▇': "█", '▉': "█", '▊': "▌", '▋': "▌",
	'━': "─", '┃': "│",
	// Icons.
	'⊕': "+", '⌕': "○", '▤': "≡", '◈': "◆", '◉': "●", '◐': "●", '⬢': "●",
	'▶': "►", '▷': "►", '◀': "◄", '◁': "◄", '▸': "►", '▹': "►", '◂': "◄", '❯': ">", '‣': "►",
	// Arrows.
	'↳': "└", '↖': "↑", '↗': "↑", '↘': "↓", '↙': "↓", '↦': "→", '↩': "←", '↪': "→", '↼': "←", '⇀': "→",
	'⇄': "↔", '⇌': "↔", '⇐': "←", '⇑': "↑", '⇓': "↓", '⟵': "←", '⟶': "→", '⟷': "↔", '⟸': "←", '⟹': "→",
	'⟺': "↔", '⟳': "~", '⟼': "→",
	// Brackets.
	'⟨': "<", '⟩': ">", '⟦': "[", '⟧': "]", '⌈': "[", '⌉': "]", '⌊': "[", '⌋': "]",
	// Math (markdown TeX).
	'∃': "E", '∄': "E", '∅': "Ø", '∈': "e", '∉': "e", '∋': "e", '∓': "±", '∖': "\\", '∗': "*", '∘': "°",
	'∝': "~", '∣': "|", '∤': "|", '∥': "‖", '∦': "‖", '∼': "~", '≃': "≈", '≅': "≈", '≐': "=", '≪': "«", '≫': "»",
	'⊂': "(", '⊃': ")", '⊆': "(", '⊇': ")", '⊗': "x", '⊙': "o", '⊢': "├", '⊤': "┬", '⋯': "…", '⋮': ":", '⋆': "*",
}

// ConsoleSafe replaces the characters of s that conhost cannot draw with ones
// it can, one cell for one cell, so the layout stays the same. Escape
// sequences pass through unchanged. Characters with no replacement become "?".
func ConsoleSafe(s string) string {
	ascii := true
	for k := 0; k < len(s); k++ {
		if s[k] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == 0x1b { // copy an escape sequence whole: its parameters may hold non-ASCII text (titles, links)
			j := ansiEnd(s, i)
			if j <= i {
				j = i + 1
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		if c < utf8.RuneSelf {
			b.WriteByte(c)
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		b.WriteString(consoleRune(r, s[i:i+n]))
		i += n
	}
	return b.String()
}

func consoleRune(r rune, orig string) string {
	// Only symbols are swapped: letters of every script (and the user's own
	// text in them) stay as they are, since the console fonts link to fonts for them.
	symbol := (r >= 0x2000 && r <= 0x2BFF) || (r >= 0xE000 && r <= 0xF8FF) || r >= 0x1F000
	if !symbol || consoleRunes[r] || r == 0x200D || r == 0x200B {
		return orig
	}
	for _, rg := range consoleRanges {
		if r >= rg[0] && r <= rg[1] {
			return orig
		}
	}
	w := Width(orig)
	if w <= 0 {
		return orig // combining marks and other zero-width characters
	}
	sub, ok := consoleSubst[r]
	if !ok {
		sub = "?"
	}
	if w > 1 {
		sub += strings.Repeat(" ", w-1)
	}
	return sub
}

// ConsoleGlyphsNeeded reports whether the TUI runs in the classic Windows
// console. Windows Terminal (WT_SESSION), VS Code (TERM_PROGRAM), ConEmu,
// Git Bash (MSYSTEM), Alacritty and WezTerm draw every character, so they keep
// them. BELLU_TUI_GLYPHS=unicode or =console overrides the guess.
func ConsoleGlyphsNeeded(goos string, getenv func(string) string) bool {
	switch getenv("BELLU_TUI_GLYPHS") {
	case "unicode":
		return false
	case "console":
		return true
	}
	if goos != "windows" {
		return false
	}
	for _, k := range []string{"WT_SESSION", "TERM_PROGRAM", "ConEmuANSI", "MSYSTEM", "ALACRITTY_LOG", "WEZTERM_PANE"} {
		if getenv(k) != "" {
			return false
		}
	}
	return true
}
