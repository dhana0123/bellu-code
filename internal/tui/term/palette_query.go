package term

import (
	"fmt"
	"image/color"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// PaletteTimeout is the longest the TUI waits for all answers to the palette
// query (Requirement 21.102).
const PaletteTimeout = 200 * time.Millisecond

// PaletteQuerySeq returns the queries for the palette entries 0 to 15 (OSC 4),
// the default foreground (OSC 10) and the default background (OSC 11). Each is
// terminated with ST.
func PaletteQuerySeq() string {
	var b strings.Builder
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&b, "\x1b]4;%d;?\x1b\\", i)
	}
	b.WriteString("\x1b]10;?\x1b\\")
	b.WriteString("\x1b]11;?\x1b\\")
	return b.String()
}

// ParseXColor parses a terminal color answer: `rgb:R/G/B` with one to four hex
// digits per channel, or `#rrggbb`.
func ParseXColor(s string) (theme.RGB, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "#") && len(s) == 7 {
		v, err := strconv.ParseUint(s[1:], 16, 32)
		if err != nil {
			return theme.RGB{}, false
		}
		return theme.RGB{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}, true
	}
	if !strings.HasPrefix(s, "rgb:") {
		return theme.RGB{}, false
	}
	parts := strings.Split(s[4:], "/")
	if len(parts) != 3 {
		return theme.RGB{}, false
	}
	var out [3]uint8
	for i, p := range parts {
		if p == "" || len(p) > 4 {
			return theme.RGB{}, false
		}
		v, err := strconv.ParseUint(p, 16, 16)
		if err != nil {
			return theme.RGB{}, false
		}
		max := uint64(1)<<(4*uint(len(p))) - 1
		out[i] = uint8((v*255 + max/2) / max)
	}
	return theme.RGB{R: out[0], G: out[1], B: out[2]}, true
}

// PaletteReplies collects the answers to PaletteQuerySeq. The zero value is
// ready to use.
type PaletteReplies struct {
	palette [16]theme.RGB
	have    [16]bool
	fg, bg  theme.RGB
	hasFG   bool
	hasBG   bool
}

// Add reads one OSC answer, with or without its ESC ] prefix and terminator,
// and reports whether it was one of the expected answers.
func (r *PaletteReplies) Add(osc string) bool {
	s := strings.TrimPrefix(osc, "\x1b]")
	s = strings.TrimRight(s, "\a\x1b\\")
	if i := strings.Index(s, "\x1b]"); i >= 0 { // two answers in one read
		return r.Add(s[:i]) && r.Add(s[i:])
	}
	cmd, rest, ok := strings.Cut(s, ";")
	if !ok {
		return false
	}
	switch cmd {
	case "4":
		idx, val, ok := strings.Cut(rest, ";")
		if !ok {
			return false
		}
		n, err := strconv.Atoi(idx)
		c, good := ParseXColor(val)
		if err != nil || n < 0 || n > 15 || !good {
			return false
		}
		r.palette[n], r.have[n] = c, true
		return true
	case "10", "11":
		c, good := ParseXColor(rest)
		if !good {
			return false
		}
		r.SetColor(cmd == "10", c)
		return true
	}
	return false
}

// SetColor records the default foreground (fg) or background from a typed
// terminal answer.
func (r *PaletteReplies) SetColor(fg bool, c theme.RGB) {
	if fg {
		r.fg, r.hasFG = c, true
	} else {
		r.bg, r.hasBG = c, true
	}
}

// FromColor converts a color.Color of a typed terminal answer.
func FromColor(c color.Color) theme.RGB {
	r, g, b, _ := c.RGBA()
	return theme.RGB{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8)}
}

// Background returns the default background when it was reported.
func (r *PaletteReplies) Background() (theme.RGB, bool) { return r.bg, r.hasBG }

// Missing returns the number of expected answers that have not arrived.
func (r *PaletteReplies) Missing() int {
	n := 0
	for _, h := range r.have {
		if !h {
			n++
		}
	}
	if !r.hasFG {
		n++
	}
	if !r.hasBG {
		n++
	}
	return n
}

// Complete reports whether all 18 answers arrived.
func (r *PaletteReplies) Complete() bool { return r.Missing() == 0 }

// Result returns the answers. ok is false until Complete.
func (r *PaletteReplies) Result() (palette [16]theme.RGB, fg, bg theme.RGB, ok bool) {
	return r.palette, r.fg, r.bg, r.Complete()
}

// QueryPalette writes the queries to w and reads answers from replies until
// all arrived or timeout passed (PaletteTimeout when zero). It returns what
// was collected; check Complete. A closed replies channel ends the wait.
func QueryPalette(w io.Writer, replies <-chan string, timeout time.Duration) (*PaletteReplies, error) {
	if timeout <= 0 {
		timeout = PaletteTimeout
	}
	r := &PaletteReplies{}
	if _, err := io.WriteString(w, PaletteQuerySeq()); err != nil {
		return r, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for !r.Complete() {
		select {
		case s, ok := <-replies:
			if !ok {
				return r, nil
			}
			r.Add(s)
		case <-timer.C:
			return r, nil
		}
	}
	return r, nil
}
