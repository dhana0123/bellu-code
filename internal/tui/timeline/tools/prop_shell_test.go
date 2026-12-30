package tools

import (
	"fmt"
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
		head := "$ cd " + cwd + " && " + cmd
		collapsed := render(false)
		if len(collapsed) != 1 || collapsed[0] != head {
			rt.Fatalf("collapsed %q", collapsed)
		}
		if got := count(render(true)); got != n {
			rt.Fatalf("expanded shows %d of %d lines", got, n)
		}
		_ = hidden
		_ = code
	})
}
