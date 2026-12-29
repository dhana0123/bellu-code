package session

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/composerui"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// The Prompt_Footer (Requirement 8.9, 8.10, 8.8): one line under the prompt.
// On the left it shows what runs (subagents, scripts, shells), then the context
// tokens with the percent, the cost and the extras `% cache` and `$ sub`. On
// the right it shows `esc interrupt` (`esc again to interrupt` after the first
// press) while the agent runs, and otherwise `shift+tab agents  ctrl+p
// commands` when nothing is on the left and "Shortcut hints" is on.

// footerNarrow is the width below which the shortcut hints are hidden.
const footerNarrow = 44

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// thousands writes n with a comma between groups of three digits.
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func money(v float64) string { return fmt.Sprintf("$%.2f", v) }

// footerLive lists what runs under the session: subagents, scripts and shells.
// The Core reports no image or video jobs, so those counts stay out.
func footerLive(env app.Env, id string) []string {
	st := env.State
	ss := st.Sessions[id]
	subagents := 0
	for _, x := range st.SessionList {
		if x.ParentID == id && x.Busy {
			subagents++
		}
	}
	shells := 0
	jt := panels.JobTabsOf(id)
	subagents = max(subagents, len(jt.Data.Children))
	for _, sh := range jt.Data.Shells {
		if panels.JobShellRunning(sh) {
			shells++
		}
	}
	scripts := len(codemodeJobs(ss))
	var out []string
	if scripts > 0 {
		out = append(out, plural(scripts, "script"))
	}
	if subagents > 0 {
		out = append(out, plural(subagents, "subagent"))
	}
	if shells > 0 {
		out = append(out, plural(shells, "shell"))
	}
	return out
}

// footerUsage returns the core items (context, cost) and the extras (cache,
// subagent cost) of a session.
func footerUsage(st store.State, id string) (core, extras []string) {
	ss := st.Sessions[id]
	if ss == nil {
		return nil, nil
	}
	strip := store.StatusStripOf(st, id)
	if tok := ss.Meta.TokensInput; tok > 0 || strip.HasContext {
		item := thousands(tok)
		if strip.HasContext {
			item += " (" + strip.ContextText() + ")"
		}
		core = append(core, item)
	}
	own := ss.Meta.Cost
	sub := 0.0
	if ss.Meta.ParentID == "" {
		for cid, c := range st.Sessions {
			if cid != id && c != nil && c.Meta.ParentID == id {
				sub += c.Meta.Cost
			}
		}
	}
	if total := own + sub; total > 0 {
		core = append(core, money(total))
	}
	if read := ss.Meta.TokensCacheRead; read > 0 {
		if den := read + ss.Meta.TokensInput; den > 0 {
			extras = append(extras, fmt.Sprintf("%d%% cache", int(float64(read)*100/float64(den)+0.5)))
		}
	}
	if sub > 0 {
		extras = append(extras, money(sub)+" sub")
	}
	return core, extras
}

// fitUsage sheds the extras one by one, then the core items, until the text
// fits in room cells (the reference sheds in the same order).
func fitUsage(core, extras []string, room int) []string {
	for keep := len(extras); keep >= 0; keep-- {
		items := append(append([]string{}, core...), extras[:keep]...)
		if len(items) > 0 && render.Width(strings.Join(items, " · ")) <= room {
			return items
		}
	}
	return nil
}

// promptFooter draws the one-line Prompt_Footer of the session in w cells. It
// is "" when the width is below 2.
func (v *View) promptFooter(env app.Env, id string, w int) string {
	if w < 2 {
		return ""
	}
	paint := composerui.NewPainter(v.profile(env))
	weak := func(s string) string { return paint("text-weak", s) }
	base := func(s string) string { return paint("text-strong", s) }

	// Right side: interrupt wording while running, else the shortcut hints.
	rightPlain, right := "", ""
	busy := env.State.Busy(id)
	armed := false
	if s := v.per[id]; s != nil {
		if s.intPending && !busy {
			s.intPending, s.interrupt = false, store.InterruptState{}
		}
		armed = s.interrupt.Armed && env.Now.UnixMilli()-s.interrupt.At <= store.InterruptWindowMS
	}
	if busy {
		word := "interrupt"
		if armed {
			word = "again to interrupt"
		}
		rightPlain = "esc " + word
		if armed {
			right = paint("warning", "esc "+word)
		} else {
			right = base("esc") + " " + weak(word)
		}
	}

	live := footerLive(env, id)
	core, extras := footerUsage(env.State, id)
	hints := env.State.Prefs.Bool(prefs.KeyShortcutHints) && w >= footerNarrow

	var left []string
	leftPlain := ""
	if len(live) > 0 {
		left = append(left, weak(strings.Join(live, " · ")))
		leftPlain = strings.Join(live, " · ")
	}
	reserve := render.Width(rightPlain)
	if reserve > 0 {
		reserve += 2
	}
	room := w - render.Width(leftPlain) - reserve
	if leftPlain != "" {
		room -= 3 // " · "
	}
	if items := fitUsage(core, extras, room); len(items) > 0 {
		txt := strings.Join(items, " · ")
		if leftPlain != "" {
			leftPlain += " · "
			left = append(left, weak(" · "))
		}
		leftPlain += txt
		left = append(left, weak(txt))
	}
	if leftPlain == "" && right == "" && hints {
		agent := env.Keys.Display(keys.ActAgentNext)
		if agent == "" {
			agent = "shift+tab"
		}
		palette := env.Keys.Display(keys.ActPalette)
		if palette == "" {
			palette = "ctrl+p"
		}
		rightPlain = agent + " agents  " + palette + " commands"
		right = base(agent) + " " + weak("agents") + "  " + base(palette) + " " + weak("commands")
	}
	if rightPlain != "" && render.Width(leftPlain)+2+render.Width(rightPlain) > w {
		right, rightPlain = "", ""
	}
	if leftPlain == "" && right == "" {
		return ""
	}
	gap := w - render.Width(leftPlain) - render.Width(rightPlain)
	if gap < 0 {
		gap = 0
	}
	return strings.Join(left, "") + strings.Repeat(" ", gap) + right
}
