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

// promptFooter draws the one-line Prompt_Footer of the session in w cells:
// running jobs and the interrupt wording on the left, the variant, agent and
// command palette hints on the right. The token usage is in the title row.
func (v *View) promptFooter(env app.Env, id string, w int) string {
	if w < 2 {
		return ""
	}
	paint := composerui.NewPainter(v.profile(env))
	weak := func(s string) string { return paint("text-weak", s) }
	base := func(s string) string { return paint("text-strong", s) }

	busy := env.State.Busy(id)
	armed := false
	if s := v.per[id]; s != nil {
		if s.intPending && !busy {
			s.intPending, s.interrupt = false, store.InterruptState{}
		}
		armed = s.interrupt.Armed && env.Now.UnixMilli()-s.interrupt.At <= store.InterruptWindowMS
	}
	var left []string
	leftPlain := ""
	addLeft := func(plain, painted string) {
		if leftPlain != "" {
			leftPlain += "  "
			left = append(left, "  ")
		}
		leftPlain += plain
		left = append(left, painted)
	}
	if busy {
		if armed {
			addLeft("esc again to interrupt", paint("warning", "esc again to interrupt"))
		} else {
			addLeft("esc interrupt", base("esc")+" "+weak("interrupt"))
		}
	}
	if live := footerLive(env, id); len(live) > 0 {
		txt := strings.Join(live, " · ")
		addLeft(txt, weak(txt))
	}

	rightPlain, right := "", ""
	if env.State.Prefs.Bool(prefs.KeyShortcutHints) && w >= footerNarrow {
		prof := v.profile(env)
		type hintItem struct{ key, word string }
		key := func(a keys.Action, def string) string {
			if k := env.Keys.Display(a); k != "" {
				return k
			}
			return def
		}
		sessions := "ctrl+↑↓"
		if n, p := key(ActSidebarSessionNext, "ctrl+down"), key(ActSidebarSessionPrev, "ctrl+up"); n != "ctrl+down" || p != "ctrl+up" {
			sessions = p + "/" + n
		}
		// Least needed first: a narrow row drops hints from the left.
		items := []hintItem{
			{sessions, "sessions"},
			{key(keys.ActSidebar, "ctrl+s"), "sidebar"},
			{key(keys.ActVariantCycle, "ctrl+t"), "variants"},
			{key(keys.ActAgentNext, "shift+tab"), "agents"},
			{key(keys.ActPalette, "ctrl+p"), "commands"},
		}
		width := func(list []hintItem) int {
			n := 0
			for i, h := range list {
				if i > 0 {
					n += 2
				}
				n += composerui.KeyCapWidth(prof, h.key) + 1 + render.Width(h.word)
			}
			return n
		}
		room := w - render.Width(leftPlain)
		if leftPlain != "" {
			room -= 2
		}
		for len(items) > 0 && width(items) > room {
			items = items[1:]
		}
		for i, h := range items {
			if i > 0 {
				right += "  "
			}
			// The key is a keycap: the key on a small gray chip.
			right += composerui.KeyCap(prof, h.key) + " " + weak(h.word)
		}
		if len(items) > 0 {
			rightPlain = strings.Repeat(" ", width(items))
		}
	}
	if leftPlain == "" && right == "" {
		return ""
	}
	gap := max(w-render.Width(leftPlain)-render.Width(rightPlain), 0)
	return strings.Join(left, "") + strings.Repeat(" ", gap) + right
}
