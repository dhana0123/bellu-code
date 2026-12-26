package session

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

var hdPctRe = regexp.MustCompile(`^(\d{1,3})%$`)

// Feature: bellu-code-tui, Property 32: Context usage and header text are bounded
// **Validates: Requirements 9.21, 13.1, 13.2**
func TestPropHeaderContextUsageBounded(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		used := rapid.OneOf(
			rapid.Int64Range(-5, 5),
			rapid.Int64Range(0, 2_000_000),
			rapid.Int64Range(0, 1<<40),
		).Draw(rt, "used")
		limit := rapid.OneOf(
			rapid.Just(int64(0)),
			rapid.Int64Range(-5, 5),
			rapid.Int64Range(1, 2_000_000),
		).Draw(rt, "limit")

		pct, ok := store.ContextPercentOf(used, limit)
		if want := limit > 0 && used >= 0; ok != want {
			rt.Fatalf("ok=%v, want %v (used=%d limit=%d)", ok, want, used, limit)
		}
		if ok && (pct < 0 || pct > 100) {
			rt.Fatalf("pct %d out of range (used=%d limit=%d)", pct, used, limit)
		}
		if !ok && pct != 0 {
			rt.Fatalf("unknown usage returned pct %d", pct)
		}
		if used > limit && limit > 0 && pct != 100 {
			rt.Fatalf("usage over limit gave %d, want 100", pct)
		}

		// Status strip over a real state.
		r := newRig(t, 100, 24)
		st := r.h.State()
		st.Sessions["s1"].Meta.TokensInput = used
		st.Models = store.ModelCatalog{Models: []wire.ModelEntry{
			{ProviderID: "pr", ModelID: "m1", Name: "M", ContextLimit: int(limit)},
		}}
		txt := store.StatusStripOf(st, "s1").ContextText()
		if ok {
			m := hdPctRe.FindStringSubmatch(txt)
			if m == nil {
				rt.Fatalf("context text %q is not an integer percent", txt)
			}
		} else if txt != store.ContextPlaceholder {
			rt.Fatalf("context text %q, want placeholder", txt)
		}

		// Header line.
		word := rapid.StringOfN(rapid.RuneFrom([]rune("abcXYZ019 -_世界é")), 0, 120, -1)
		title := strings.TrimSpace(rapid.OneOf(word, rapid.StringOfN(rapid.RuneFrom([]rune("ab ")), 0, 300, -1)).Draw(rt, "title"))
		ident := rapid.StringMatching(`[a-z0-9]{0,30}`)
		project := ident.Draw(rt, "project")
		agent := ident.Draw(rt, "agent")
		model := ident.Draw(rt, "model")
		w := rapid.IntRange(20, 200).Draw(rt, "width")

		st.ActiveAgent = agent
		st.Selection.Model = wire.ModelRef{}
		st.Sessions["s1"].Meta.Title = title
		st.Sessions["s1"].Meta.ProjectID = ""
		st.Sessions["s1"].Meta.Directory = "/x/" + project
		st.SessionList = nil
		st.Projects = nil
		st.Models.Models[0].Name = model
		if model == "" {
			model = "m1" // the header falls back to the model id
		}
		env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
		hd := New(Deps{Profile: theme.Profile{NoColor: true}}).header(env, "s1", w)

		if render.Width(hd) > w {
			rt.Fatalf("header width %d exceeds %d: %q", render.Width(hd), w, hd)
		}
		shownTitle := title
		if shownTitle == "" {
			shownTitle = "New session"
		}
		if project == "" {
			project = "x" // projectName of "/x/"
		}
		if agent == "" {
			agent = "build" // the session's own agent shows when none is active
		}
		var rest []string
		for _, p := range []string{project, agent, model, txt} {
			if p != "" {
				rest = append(rest, p)
			}
		}
		tail := " · " + strings.Join(rest, " · ")
		if render.Width(tail) > w-4 {
			// The header keeps only the title when the tail leaves under 4 cells.
			if hd != render.Truncate(shownTitle, w) {
				rt.Fatalf("tail-less header %q, want %q", hd, render.Truncate(shownTitle, w))
			}
		} else if render.Width(shownTitle)+render.Width(tail) <= w {
			if hd != shownTitle+tail {
				rt.Fatalf("title truncated though it fits: %q (want %q)", hd, shownTitle+tail)
			}
		} else if !strings.HasSuffix(hd, tail) {
			rt.Fatalf("tail was cut before the title: %q", hd)
		}
	})
}
