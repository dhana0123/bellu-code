package session

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 99: The sidebar footer fits the sidebar
// **Validates: Requirements 22.59, 22.60**
func TestPropFooterFitsAndKeepsBranchAndVersion(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		home := "/home/" + rapid.StringMatching(`[a-z]{1,6}`).Draw(t, "user")
		var dir string
		switch rapid.IntRange(0, 2).Draw(t, "where") {
		case 0:
			dir = home + rapid.StringMatching(`(/[a-z世é]{1,10}){0,6}`).Draw(t, "below")
		case 1:
			dir = "/srv" + rapid.StringMatching(`(/[a-z世é]{1,10}){0,6}`).Draw(t, "elsewhere")
		default:
			dir = home + "x" + rapid.StringMatching(`(/[a-z]{1,10}){0,3}`).Draw(t, "sibling") // shares the prefix, not below home
		}
		branch := rapid.StringMatching(`([a-z世]{1,8}(/[a-z0-9-]{1,8}){0,2})?`).Draw(t, "branch")
		version := rapid.SampledFrom([]string{"", "1.2.3", "v2.0", "dev-build", "0.0.1-rc.1+build.5"}).Draw(t, "version")
		w := rapid.IntRange(8, 80).Draw(t, "width")
		rows := rapid.IntRange(1, 2).Draw(t, "rows")

		lines := FooterLines(dir, home, branch, version, w, rows)
		if len(lines) != rows {
			t.Fatalf("%d lines, want %d", len(lines), rows)
		}
		for _, l := range lines {
			if render.Width(l) > w {
				t.Fatalf("%q is %d wide, sidebar %d", l, render.Width(l), w)
			}
		}
		if suffix := ":" + branch; branch != "" && render.Width(suffix) < w && !strings.HasSuffix(lines[0], suffix) {
			t.Fatalf("branch suffix %q cut in %q at width %d", suffix, lines[0], w)
		}
		if rows == 2 {
			switch {
			case version == "":
				if lines[1] != "dev" {
					t.Fatalf("version line %q, want dev", lines[1])
				}
			default:
				// The text of the version, with the `v` the footer puts before a number.
				if !strings.HasSuffix(lines[1], version) && !strings.HasPrefix(version, strings.TrimSuffix(strings.TrimPrefix(lines[1], "v"), render.Ellipsis)) {
					t.Fatalf("version line %q does not show %q", lines[1], version)
				}
				if render.Width("v"+version) <= w && !strings.HasSuffix(lines[1], version) {
					t.Fatalf("version %q cut at width %d: %q", version, w, lines[1])
				}
			}
		}
	})
}

// Feature: bellu-code-tui, Property 92: ShortenPath returns text no wider than the width that starts with ~ exactly when the path is below the home directory and is not cut
// **Validates: Requirements 22.59, 22.62**
func TestPropShortenPathStartsWithTildeExactlyBelowHome(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		home := "/home/" + rapid.StringMatching(`[a-z]{1,6}`).Draw(t, "user")
		rest := rapid.StringMatching(`(/[a-z0-9世é]{1,12}){0,6}`).Draw(t, "rest")
		var path string
		below := false
		switch rapid.IntRange(0, 2).Draw(t, "where") {
		case 0:
			path, below = home+rest, true
		case 1:
			path = "/srv" + rest
		default:
			path = home + "x" + rest // shares the prefix of the home directory
		}
		w := rapid.IntRange(1, 90).Draw(t, "width")
		got := ShortenPath(path, home, w)
		if render.Width(got) > w {
			t.Fatalf("%q is %d wide, limit %d", got, render.Width(got), w)
		}
		if cut := strings.HasPrefix(got, render.Ellipsis); !cut {
			if starts := strings.HasPrefix(got, "~"); starts != below {
				t.Fatalf("path %q home %q width %d gave %q (below %v)", path, home, w, got, below)
			}
			if below && got != "~"+path[len(home):] {
				t.Fatalf("below home but %q is not the ~ form of %q", got, path)
			}
			if !below && got != path {
				t.Fatalf("not below home but %q differs from %q", got, path)
			}
		}
	})
}
