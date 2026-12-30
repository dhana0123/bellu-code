package timeline

import (
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"pgregory.net/rapid"
)

const samplePatch = "--- a/f.go\n+++ b/f.go\n@@ -3,3 +3,3 @@\n keep\n-old line\n+new line\n tail\n"

func testProfile(t testing.TB, noColor bool) theme.Profile {
	th, err := theme.Bellu()
	if err != nil {
		t.Fatal(err)
	}
	return theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor, NoColor: noColor}
}

func TestDiffParseLineNumbers(t *testing.T) {
	ls := ParseDiff(samplePatch)
	if len(ls) != 5 || ls[0].Kind != DiffHunk {
		t.Fatalf("lines: %+v", ls)
	}
	if ls[2].Kind != DiffDelete || ls[2].Old != 4 || ls[3].Kind != DiffAdd || ls[3].New != 4 || ls[4].Old != 5 || ls[4].New != 5 {
		t.Fatalf("numbers: %+v", ls)
	}
}

func TestDiffLayoutThreshold(t *testing.T) {
	p := testProfile(t, false)
	if strings.Contains(strings.Join(RenderDiff(samplePatch, 119, p), "\n"), "│") {
		t.Fatal("119 must be unified")
	}
	if !strings.Contains(strings.Join(RenderDiff(samplePatch, 120, p), "\n"), "│") {
		t.Fatal("120 must be split")
	}
}

func TestDiffColorAndNoColor(t *testing.T) {
	out := strings.Join(RenderDiff(samplePatch, 80, testProfile(t, false)), "\n")
	if !strings.Contains(out, "38;2;") || !strings.Contains(out, "+new line") || !strings.Contains(out, "-old line") {
		t.Fatalf("color output: %q", out)
	}
	nc := strings.Join(RenderDiff(samplePatch, 130, testProfile(t, true)), "\n")
	if strings.Contains(nc, "38;") || strings.Contains(nc, "48;") {
		t.Fatalf("color in NO_COLOR: %q", nc)
	}
	if !strings.Contains(nc, "\x1b[1m+new line") || !strings.Contains(nc, "\x1b[4m-old line") {
		t.Fatalf("attrs/markers missing: %q", nc)
	}
}

func TestDiffWidthBounded(t *testing.T) {
	for _, w := range []int{20, 80, 119, 120, 200} {
		for _, l := range RenderDiff(strings.Replace(samplePatch, "new line", strings.Repeat("x", 300), 1), w, testProfile(t, false)) {
			if render.Width(l) > w {
				t.Fatalf("width %d: line %d cols", w, render.Width(l))
			}
		}
	}
}

// Property 24: layout depends only on width and content survives a resize.
func TestDiffLayoutContentProperty(t *testing.T) {
	p := testProfile(t, true)
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 8).Draw(t, "n")
		var sb strings.Builder
		sb.WriteString("@@ -1,1 +1,1 @@\n")
		var want []string
		for i := 0; i < n; i++ {
			kind := rapid.SampledFrom([]string{"+", "-", " "}).Draw(t, "kind")
			text := rapid.StringMatching(`[a-z]{1,8}`).Draw(t, "text")
			sb.WriteString(kind + text + "\n")
			if kind != " " {
				want = append(want, kind+text)
			}
		}
		patch := sb.String()
		w1 := rapid.IntRange(40, 119).Draw(t, "narrow")
		w2 := rapid.IntRange(120, 240).Draw(t, "wide")
		if IsSplitDiff(w1) || !IsSplitDiff(w2) {
			t.Fatal("layout not a function of width")
		}
		got := func(lines []DiffLine) []string {
			var s []string
			for _, l := range lines {
				switch l.Kind {
				case DiffAdd:
					s = append(s, "+"+l.Text)
				case DiffDelete:
					s = append(s, "-"+l.Text)
				}
			}
			sort.Strings(s)
			return s
		}(ParseDiff(patch))
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %v want %v", got, want)
		}
		for _, w := range []int{w1, w2} {
			joined := strings.Join(RenderDiff(patch, w, p), "\n")
			for _, x := range want {
				if !strings.Contains(joined, x[1:]) {
					t.Fatalf("width %d lost %q", w, x)
				}
			}
		}
	})
}
