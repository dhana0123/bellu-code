package composerui

import (
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Painter colors text with a Bellu_Theme token. A nil Painter leaves text plain.
type Painter func(tok theme.Token, s string) string

// NewPainter returns the Painter of a theme profile. Under NO_COLOR it emits no
// color: the primary token becomes bold.
func NewPainter(p theme.Profile) Painter {
	return func(tok theme.Token, s string) string {
		if s == "" {
			return s
		}
		if p.NoColor {
			if tok == "primary" {
				return render.Bold + s + render.Reset
			}
			return s
		}
		if p.Theme == nil {
			return s
		}
		c, err := p.Theme.Color(p.Mode, tok)
		if err != nil {
			return s
		}
		q, idx := theme.Quantize(c, p.Depth)
		var sgr string
		switch p.Depth {
		case theme.Color256:
			sgr = fmt.Sprintf("38;5;%d", idx)
		case theme.Color16:
			if idx < 8 {
				sgr = fmt.Sprintf("%d", 30+idx)
			} else {
				sgr = fmt.Sprintf("%d", 90+idx-8)
			}
		default:
			sgr = fmt.Sprintf("38;2;%d;%d;%d", q.R, q.G, q.B)
		}
		return "\x1b[" + sgr + "m" + s + render.Reset
	}
}

func (p Painter) paint(tok theme.Token, s string) string {
	if p == nil {
		return s
	}
	return p(tok, s)
}

// FooterData is what the prompt footer line shows.
type FooterData struct {
	Agent   string
	Model   string
	Variant string // "" for the default variant
	// Context is the context usage text such as "42%"; "" omits it.
	Context string
}

// FooterOf reads the footer data from the state. sessionID "" is the Home_View,
// which shows no context usage (Requirement 21.50).
func FooterOf(st store.State, sessionID string) FooterData {
	f := FooterData{Agent: st.ActiveAgent}
	ref := st.Selection.Model
	if ss := st.Sessions[sessionID]; sessionID != "" && ss != nil {
		if f.Agent == "" {
			f.Agent = ss.Meta.Agent
		}
		if ss.Meta.Model != nil && ref == (wire.ModelRef{}) {
			ref = *ss.Meta.Model
		}
	}
	f.Model = modelLabel(st, ref.ProviderID, ref.ModelID)
	if e := strings.TrimSpace(st.Selection.Effort); e != "" && !strings.EqualFold(e, "default") {
		f.Variant = e
	}
	if sessionID != "" {
		f.Context = store.StatusStripOf(st, sessionID).ContextText()
	}
	return f
}

func modelLabel(st store.State, provider, model string) string {
	if model == "" {
		return ""
	}
	for _, m := range st.Models.Models {
		if m.ProviderID == provider && m.ModelID == model && m.Name != "" {
			return m.Name
		}
	}
	return model
}

// Line draws the footer in at most w cells: the agent in the `primary` token, the
// model, the variant label and the context usage in the `text-weak` token. When
// the width is short the context, then the variant, are dropped before the
// model is cut.
func (f FooterData) Line(w int, paint Painter) string {
	if w <= 0 {
		return ""
	}
	type part struct {
		text string
		tok  theme.Token
	}
	build := func(withVariant, withCtx bool) []part {
		var ps []part
		if f.Agent != "" {
			ps = append(ps, part{f.Agent, "primary"})
		}
		if f.Model != "" {
			ps = append(ps, part{f.Model, "text-strong"})
		}
		if withVariant && f.Variant != "" {
			ps = append(ps, part{f.Variant, "text-weak"})
		}
		if withCtx && f.Context != "" {
			ps = append(ps, part{f.Context, "text-weak"})
		}
		return ps
	}
	width := func(ps []part) int {
		n := 0
		for i, p := range ps {
			if i > 0 {
				n += 3
			}
			n += render.Width(p.text)
		}
		return n
	}
	ps := build(true, true)
	if width(ps) > w {
		ps = build(true, false)
	}
	if width(ps) > w {
		ps = build(false, false)
	}
	if len(ps) == 0 {
		return ""
	}
	var sb strings.Builder
	used := 0
	for i, p := range ps {
		if i > 0 {
			sb.WriteString(paint.paint("text-weak", " · "))
			used += 3
		}
		text := p.text
		if room := w - used; render.Width(text) > room {
			text = render.Truncate(text, room)
		}
		sb.WriteString(paint.paint(p.tok, text))
		used += render.Width(text)
	}
	return sb.String()
}

// Footer is FooterOf and Line in one call: the footer line of the composer of
// sessionID ("" for the Home_View). It reads the state at every frame, so a
// change of agent, model, variant or context usage shows in the next frame.
func Footer(st store.State, sessionID string, w int, paint Painter) string {
	return FooterOf(st, sessionID).Line(w, paint)
}

// KeyCap draws a key name as a small keycap: the key in the strong text on a
// gray chip with a space on each side. Without color it is the key alone, and
// KeyCapWidth gives the width either way.
func KeyCap(p theme.Profile, key string) string {
	bg := render.TokenBGSGR(p, "surface-raised-base-hover")
	if p.NoColor || bg == "" {
		return key
	}
	// The first space carries the background alone and the key the text
	// color, so no SGR sets both at once from the reset state: some terminals
	// misread that sequence once it is reduced to 256 colors.
	return bg + " " + render.TokenSGR(p, "text-strong") + key + " " + render.Reset
}

// KeyCapWidth is the width of KeyCap(p, key).
func KeyCapWidth(p theme.Profile, key string) int {
	if p.NoColor || render.TokenBGSGR(p, "surface-raised-base-hover") == "" {
		return render.Width(key)
	}
	return render.Width(key) + 2
}
