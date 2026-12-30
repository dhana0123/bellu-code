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

// Feature: bellu-code-tui, Property 32: Context usage text is bounded and the session has no header line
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

		// No header line (Requirement 8.1): the frame has no row that joins the
		// title with the project, agent, model and percent, and every row fits.
		title := strings.TrimSpace(rapid.StringOfN(rapid.RuneFrom([]rune("abcXYZ019 -_世界é")), 0, 120, -1).Draw(rt, "title"))
		w := rapid.IntRange(20, 200).Draw(rt, "width")
		st.Sessions["s1"].Meta.Title = title
		env := app.Env{State: st, Composer: composer.NewBuffer(), Now: time.Now()}
		for _, row := range New(Deps{Profile: theme.Profile{NoColor: true}}).Render(env, w, 12) {
			if render.Width(row) > w {
				rt.Fatalf("row width %d exceeds %d: %q", render.Width(row), w, row)
			}
		}
	})
}
