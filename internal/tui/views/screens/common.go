package screens

import (
	"os"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Dialog kinds of the screens.
const (
	KindDiagnostics store.DialogKind = "screens.diagnostics"
	KindUpdate      store.DialogKind = "screens.update"
	KindThemeLock   store.DialogKind = "screens.theme_lock"
)

// Effect kinds the screens ask the app to run. Args per kind are listed
// beside each.
const (
	EffCopy        store.EffectKind = "screens.copy"         // text, label
	EffUpdateCheck store.EffectKind = "screens.update_check" // (none)
	EffUpdateStart store.EffectKind = "screens.update_start" // (none)
	EffUpdateNext  store.EffectKind = "screens.update_next"  // (none)
	EffTimer       store.EffectKind = "screens.timer"        // tag, ms
	EffReload      store.EffectKind = "screens.reload"       // (none)
)

// WordmarkRows is the Bellu wordmark, three rows of half blocks.
var WordmarkRows = []string{
	"█▀▄ █▀▀ █   █   █ █",
	"█▀▄ █▀  █   █   █ █",
	"▀▀  ▀▀▀ ▀▀▀ ▀▀▀ ▀▀▀",
}

// Name is the product name shown next to the wordmark.
const Name = "Bellu Code"

// Painter colors text with Bellu_Theme tokens.
type Painter struct {
	Mode    theme.Mode
	NoColor bool
	// Colors is the theme to paint with; nil is the Bellu theme.
	Colors *theme.Theme
}

// PainterFor returns a painter for a mode string ("light" or anything else
// for dark). NO_COLOR turns color off.
func PainterFor(mode string) Painter {
	p := Painter{Mode: theme.Dark, NoColor: os.Getenv("NO_COLOR") != ""}
	if mode == "light" {
		p.Mode = theme.Light
	}
	return p
}

// PainterWith is PainterFor with the theme the state holds (nil: Bellu).
func PainterWith(mode string, colors *theme.Theme) Painter {
	p := PainterFor(mode)
	p.Colors = colors
	return p
}

// Paint returns s in the foreground color of tok; unknown tokens and NO_COLOR
// leave s as it is.
func (p Painter) Paint(tok theme.Token, s string) string {
	if s == "" || p.NoColor {
		return s
	}
	bellu := theme.Or(p.Colors)
	if bellu == nil {
		return s
	}
	c, err := bellu.Color(p.Mode, tok)
	if err != nil {
		return s
	}
	return fg(c) + s + "\x1b[0m"
}

func fg(c theme.RGB) string {
	return "\x1b[38;2;" + strconv.Itoa(int(c.R)) + ";" + strconv.Itoa(int(c.G)) + ";" + strconv.Itoa(int(c.B)) + "m"
}

// fit truncates s to w cells and pads it with spaces to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = render.Truncate(s, w)
	if n := render.Width(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// center places s in the middle of w cells. It does not truncate.
func center(s string, w int) string {
	n := render.Width(s)
	if n >= w {
		return s
	}
	return strings.Repeat(" ", (w-n)/2) + s
}

// lastLines returns the last n lines.
func lastLines(lines []string, n int) []string {
	if len(lines) > n {
		return lines[len(lines)-n:]
	}
	return lines
}

// emitter collects what a dialog asks the app to do.
type emitter struct{ em dialogs.Emission }

func (e *emitter) effect(kind store.EffectKind, kv ...string) {
	e.em.Effects = append(e.em.Effects, store.NewEffect(kind, kv...))
}

func (e *emitter) emit(msgs ...any) { e.em.Msgs = append(e.em.Msgs, msgs...) }

// Drain implements dialogs.Emitter.
func (e *emitter) Drain() dialogs.Emission {
	out := e.em
	e.em = dialogs.Emission{}
	return out
}
