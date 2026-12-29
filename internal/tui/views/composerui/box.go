package composerui

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// Placeholder is the empty-prompt text of the Composer box, as in the Web_App.
const Placeholder = "Plan, build, / for skills, @ for context"

// builtinAgents are the labels of the built-in primary agents.
var builtinAgents = map[string]string{"build": "Secure Build", "plan": "Secure Plan"}

// AgentLabel is the name the TUI shows for an agent id: Secure Build and
// Secure Plan for the built-in agents, else the id with a capital letter.
func AgentLabel(id string) string {
	if l, ok := builtinAgents[id]; ok {
		return l
	}
	if id == "" {
		return builtinAgents["build"]
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

// AgentToken is the color of an agent's mark: green for build, blue for
// plan, the strong text color for other agents.
func AgentToken(id string) theme.Token {
	switch id {
	case "", "build":
		return "success"
	case "plan":
		return "info"
	}
	return "warning"
}

// agentGlyph is the mark drawn before the agent name.
func agentGlyph(id string) string {
	switch id {
	case "", "build":
		return "◆"
	case "plan":
		return "≡"
	}
	return "●"
}

// Chip is a clickable span of the chip row: cells X0 up to X1 of the row.
type Chip struct {
	Kind   string // "attach", "agent" or "model"
	X0, X1 int
}

// ChipRow draws the row at the bottom of the Composer box in w cells: the
// attach mark and the agent chip on the left, the variant and model chip on
// the right. It returns the row and the chips with their cells.
func ChipRow(st store.State, sessionID string, w int, paint Painter) (string, []Chip) {
	f := FooterOf(st, sessionID)
	agent := st.ActiveAgent
	if ss := st.Sessions[sessionID]; agent == "" && sessionID != "" && ss != nil {
		agent = ss.Meta.Agent
	}
	label := AgentLabel(agent)
	left := paint.paint("text-weak", "+") + "  " + paint.paint(AgentToken(agent), agentGlyph(agent)) + " " + paint.paint("text-strong", label) + paint.paint("text-weak", " ▴")
	leftW := 3 + 2 + render.Width(label) + 2
	chips := []Chip{{Kind: "attach", X0: 0, X1: 1}, {Kind: "agent", X0: 3, X1: leftW}}

	// The model, with the variant before it when one is set; "Default" only
	// when neither is known.
	right := f.Model
	switch {
	case f.Variant != "" && f.Model != "":
		right = f.Variant + " · " + f.Model
	case f.Variant != "":
		right = f.Variant
	case f.Model == "":
		right = "Default"
	}
	right += " ▴"
	rw := render.Width(right)
	if leftW+2+rw > w {
		room := w - leftW - 2
		if room < 6 {
			return render.Truncate(left, w), chips[:min(len(chips), 2)]
		}
		right, rw = render.Truncate(right, room), room
	}
	gap := w - leftW - rw
	chips = append(chips, Chip{Kind: "model", X0: leftW + gap, X1: w})
	return left + strings.Repeat(" ", gap) + paint.paint("text-weak", right), chips
}

// Box draws the Composer as a rounded box w cells wide around the text rows,
// with the chip row at the bottom inside it. It has no background fill. It
// returns the lines and the line index of the chip row; the chips start at
// cell 2 of that line.
func Box(rows []string, chipRow string, w int, paint Painter) ([]string, int) {
	return BoxFill(rows, chipRow, w, paint, "")
}

// BoxFill is Box with the inside of the box on the background bg (an SGR
// sequence such as a gray of TokenBGSGR); "" leaves it without a fill.
func BoxFill(rows []string, chipRow string, w int, paint Painter, bg string) ([]string, int) {
	inner := max(w-4, 1)
	if bg == "" {
		edge := func(s string) string { return paint.paint("text-weaker", s) }
		line := func(s string) string {
			s = render.Truncate(s, inner)
			return edge("│") + " " + s + strings.Repeat(" ", max(inner-render.Width(s), 0)) + " " + edge("│")
		}
		out := []string{edge("╭" + strings.Repeat("─", max(w-2, 0)) + "╮")}
		for _, r := range rows {
			out = append(out, line(r))
		}
		out = append(out, line(""))
		chipAt := len(out)
		out = append(out, line(chipRow))
		return append(out, edge("╰"+strings.Repeat("─", max(w-2, 0))+"╯")), chipAt
	}
	// With a fill the box is a gray card with no outline: half blocks in the
	// fill color round it off above and below, so there is no gap between an
	// edge and the fill. The text keeps the cells it has in the outlined box.
	fg := render.BGToFG(bg)
	line := func(s string) string {
		s = render.Truncate(s, inner)
		body := "  " + s + strings.Repeat(" ", max(inner-render.Width(s), 0)) + "  "
		// Every reset inside the text puts the fill back.
		return bg + strings.ReplaceAll(strings.ReplaceAll(body, "\x1b[0m", "\x1b[0m"+bg), "\x1b[49m", bg) + render.Reset
	}
	out := []string{fg + strings.Repeat("▄", max(w, 0)) + render.Reset}
	for _, r := range rows {
		out = append(out, line(r))
	}
	out = append(out, line(""))
	chipAt := len(out)
	out = append(out, line(chipRow))
	return append(out, fg+strings.Repeat("▀", max(w, 0))+render.Reset), chipAt
}
