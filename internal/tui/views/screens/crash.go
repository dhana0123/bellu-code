package screens

import (
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
)

// Fixed Error_Screen colors (Requirement 21.111). The screen does not read
// the theme state, which may be the cause of the crash.
const (
	CrashPrimary   = "#FF4A23"
	CrashLightBG   = "#FFFFFF"
	CrashLightText = "#0A0A0A"
	CrashDarkBG    = "#0A0A0A"
	CrashDarkText  = "#FFFFFF"
)

// CrashTitle is the title of the Error_Screen.
const CrashTitle = "Bellu Code crashed"

// CrashAction is what a key on the Error_Screen asks for.
type CrashAction int

// Error_Screen actions.
const (
	CrashNone CrashAction = iota
	CrashCopy
	CrashRestart
	CrashQuit
)

// Crash is the Error_Screen: the message and stack of a panic, with the keys
// `c` (copy report), `r` (restart) and `q` (quit).
type Crash struct {
	Message string
	Stack   string
	Version string
	OS      string
	Term    string
	// Dark selects the dark background; false is white.
	Dark bool
	// NoColor draws plain text.
	NoColor bool
	// Notice is `Copied` or `Copy failed` after a copy.
	Notice string

	scroll int
}

// Report is the text `Copy report` puts on the clipboard: the version, the
// operating system, the terminal name, the message and the stack trace.
func (c *Crash) Report() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Bellu Code %s\n", orUnknown(c.Version))
	fmt.Fprintf(&b, "OS: %s\n", orUnknown(c.OS))
	fmt.Fprintf(&b, "Terminal: %s\n", orUnknown(c.Term))
	fmt.Fprintf(&b, "Error: %s\n\n", c.Message)
	b.WriteString(strings.TrimRight(c.Stack, "\n"))
	b.WriteString("\n")
	return b.String()
}

func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "unknown"
	}
	return s
}

func (c *Crash) stackLines() []string {
	return strings.Split(strings.TrimRight(c.Stack, "\n"), "\n")
}

// Key handles one key. c, r and q return their action; the arrows, page keys,
// home and end scroll the stack trace.
func (c *Crash) Key(key string, bodyRows int) CrashAction {
	page := max(bodyRows, 1)
	switch key {
	case "c":
		return CrashCopy
	case "r":
		return CrashRestart
	case "q", "ctrl+c":
		return CrashQuit
	case "up", "k":
		c.scroll--
	case "down", "j":
		c.scroll++
	case "pgup":
		c.scroll -= page
	case "pgdown", "pgdn":
		c.scroll += page
	case "home":
		c.scroll = 0
	case "end":
		c.scroll = len(c.stackLines())
	}
	c.clamp(bodyRows)
	return CrashNone
}

// Scroll moves the stack trace by n lines (the mouse wheel).
func (c *Crash) Scroll(n, bodyRows int) {
	c.scroll += n
	c.clamp(bodyRows)
}

// Offset returns the first stack line shown.
func (c *Crash) Offset() int { return c.scroll }

func (c *Crash) clamp(bodyRows int) {
	hi := max(len(c.stackLines())-max(bodyRows, 1), 0)
	c.scroll = min(max(c.scroll, 0), hi)
}

// CrashStackRows returns the number of stack lines a h-row screen shows.
func CrashStackRows(h int) int { return max(h-7, 1) }

func hexRGB(h string) (r, g, b int) {
	fmt.Sscanf(h, "#%02x%02x%02x", &r, &g, &b)
	return
}

func sgr(fgHex, bgHex string, bold bool) string {
	fr, fgc, fb := hexRGB(fgHex)
	br, bgc, bb := hexRGB(bgHex)
	s := fmt.Sprintf("\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm", fr, fgc, fb, br, bgc, bb)
	if bold {
		s = "\x1b[1m" + s
	}
	return s
}

// Render draws the screen in w x h cells. Every row is w cells wide and has
// the background color, so the screen fills the terminal.
func (c *Crash) Render(w, h int) []string {
	bg, text := CrashLightBG, CrashLightText
	if c.Dark {
		bg, text = CrashDarkBG, CrashDarkText
	}
	paint := func(s string, fgHex string, bold bool) string {
		s = fit(s, w)
		if c.NoColor {
			return s
		}
		return sgr(fgHex, bg, bold) + s + "\x1b[0m"
	}
	rows := []string{
		paint("", text, false),
		paint(" "+CrashTitle, CrashPrimary, true),
		paint("", text, false),
	}
	for _, l := range render.Wrap(c.Message, max(w-2, 1)) {
		rows = append(rows, paint(" "+l, text, false))
		if len(rows) >= max(h-5, 4) {
			break
		}
	}
	rows = append(rows, paint("", text, false), paint(" Stack trace (↑/↓ scroll)", CrashPrimary, false))
	n := max(h-len(rows)-2, 0)
	c.clamp(n)
	st := c.stackLines()
	for i := 0; i < n; i++ {
		line := ""
		if j := c.scroll + i; j < len(st) {
			line = " " + strings.ReplaceAll(st[j], "\t", "    ")
		}
		rows = append(rows, paint(line, text, false))
	}
	notice := ""
	if c.Notice != "" {
		notice = "   " + c.Notice
	}
	rows = append(rows, paint("", text, false))
	rows = append(rows, paint(" c Copy report    r Restart    q Quit"+notice, CrashPrimary, true))
	if len(rows) > h {
		rows = rows[len(rows)-h:]
	}
	for len(rows) < h {
		rows = append(rows, paint("", text, false))
	}
	return rows
}
