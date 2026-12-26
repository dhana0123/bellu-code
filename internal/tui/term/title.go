package term

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TitleBase is the terminal title of the Home_View. The Session_View appends
// the session title (Requirement 20.41).
const TitleBase = "Bellu Code"

// MaxTitleRunes is the longest terminal title the TUI sets.
const MaxTitleRunes = 80

// Terminal title stack sequences (xterm window ops 22 and 23). Push saves the
// title the terminal has now; Pop brings it back. Terminals without the stack
// ignore both.
const (
	PushTitleSeq = "\x1b[22;0t"
	PopTitleSeq  = "\x1b[23;0t"
)

// Title returns the terminal title for a view: TitleBase when session is
// empty, else "Bellu Code | <session>". Control characters are replaced by
// spaces so the text cannot end the escape sequence early, and the result is
// cut to MaxTitleRunes runes.
func Title(session string) string {
	t := TitleBase
	if s := strings.TrimSpace(session); s != "" {
		t += " | " + s
	}
	t = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, t)
	if utf8.RuneCountInString(t) > MaxTitleRunes {
		t = string([]rune(t)[:MaxTitleRunes])
	}
	return t
}

// SetTitleSeq returns the OSC 0 sequence that sets the icon and window title.
func SetTitleSeq(title string) string { return "\x1b]0;" + title + "\x07" }

// AttentionPrefix starts the terminal title while a permission or question
// request waits and the terminal is unfocused (Requirement 21.156).
const AttentionPrefix = "(!) "

// AttentionTitle returns title with AttentionPrefix, cut to MaxTitleRunes. A
// title that has the prefix already is returned unchanged.
func AttentionTitle(title string) string {
	if strings.HasPrefix(title, AttentionPrefix) {
		return title
	}
	t := AttentionPrefix + title
	if utf8.RuneCountInString(t) > MaxTitleRunes {
		t = string([]rune(t)[:MaxTitleRunes])
	}
	return t
}
