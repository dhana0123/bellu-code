package tools

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 25: Shell output truncation and expansion
//
// **Validates: Requirements 7.7, 7.8**
func TestShellTruncationProperty(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(0, 2000).Draw(rt, "lines")
		raw := rapid.OneOf(
			rapid.IntRange(-50, 1100),
			rapid.Just(0),
			rapid.IntRange(1, 1000),
		).Draw(rt, "limit")
		code := rapid.IntRange(0, 255).Draw(rt, "exit")
		cmd := "run " + rapid.StringMatching(`[a-z]{1,8}`).Draw(rt, "cmd")
		cwd := "/w/" + rapid.StringMatching(`[a-z]{1,8}`).Draw(rt, "cwd")

		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("o%d x", i)
		}
		v := ToolView{
			Tool:     "shell",
			Status:   "completed",
			Input:    Rec{"command": cmd, "workdir": cwd},
			Output:   strings.Join(out, "\n"),
			Metadata: Rec{"exit": float64(code)},
		}
		limit := raw
		switch {
		case raw == 0:
			limit = 10
		case raw < 1:
			limit = 1
		case raw > 1000:
			limit = 1000
		}
		hidden := 0
		if n > limit {
			hidden = n - limit
		}

		render := func(expanded bool) []string {
			return Shell(v, RenderCtx{Width: 80, Expanded: expanded, ShellLimit: raw})
		}
		count := func(lines []string) int {
			c := 0
			for _, l := range lines {
				if strings.HasPrefix(l, "  o") && strings.HasSuffix(l, " x") {
					c++
				}
			}
			return c
		}
		always := func(lines []string) {
			joined := strings.Join(lines, "\n")
			for _, want := range []string{"$ " + cmd, "cwd: " + cwd, fmt.Sprintf("exit: %d", code)} {
				if !strings.Contains(joined, want) {
					rt.Fatalf("missing %q in %q", want, joined)
				}
			}
		}

		collapsed := render(false)
		always(collapsed)
		if got, want := count(collapsed), n-hidden; got != want {
			rt.Fatalf("collapsed output lines = %d, want %d (n=%d limit=%d)", got, want, n, limit)
		}
		if got := count(collapsed); got > limit {
			rt.Fatalf("collapsed shows %d > limit %d", got, limit)
		}
		hint := fmt.Sprintf("(%d hidden ", hidden)
		hasHint := strings.Contains(strings.Join(collapsed, "\n"), "expand")
		if hidden > 0 {
			if !hasHint || !strings.Contains(strings.Join(collapsed, "\n"), hint) {
				rt.Fatalf("missing expand hint with %d hidden: %q", hidden, collapsed)
			}
		} else if hasHint {
			rt.Fatalf("unexpected expand hint with nothing hidden: %q", collapsed)
		}

		expanded := render(true)
		always(expanded)
		if got := count(expanded); got != n {
			rt.Fatalf("expanded shows %d lines, want %d", got, n)
		}

		if again := render(false); !reflect.DeepEqual(again, collapsed) {
			rt.Fatalf("toggling twice changed the collapsed view")
		}
	})
}
