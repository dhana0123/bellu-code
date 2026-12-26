package forbidden

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// detFiller draws 0-64 characters that cannot spell either word of the term.
func detFiller(t *rapid.T, label string) string {
	rs := rapid.SliceOfN(rapid.SampledFrom([]rune("0123456789\n.,;:!?()[]{}<>=+*/\\|~^%$#@&'\"`")), 0, 64).Draw(t, label)
	return string(rs)
}

// detCase draws a random-case rendering of the two words joined by a separator
// run of 0..20 characters from space, hyphen and underscore.
func detCase(t *rapid.T, s string) string {
	var b strings.Builder
	for i, r := range []rune(s) {
		up := rapid.Bool().Draw(t, "upper"+string(rune('a'+i%26)))
		if up {
			b.WriteString(strings.ToUpper(string(r)))
		} else {
			b.WriteString(strings.ToLower(string(r)))
		}
	}
	return b.String()
}

// Feature: bellu-code-tui, Property 51: The forbidden-term scanner detects every variant
// **Validates: Requirements 18.10, 18.2**
func TestPropDetectEveryVariant(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		prefix := detFiller(t, "prefix")
		suffix := detFiller(t, "suffix")
		sep := string(rapid.SliceOfN(rapid.SampledFrom([]rune(" -_")), 0, 20).Draw(t, "sep"))
		w1, w2 := Words()
		variant := detCase(t, w1) + sep + detCase(t, w2)
		if strings.EqualFold(Variant(sep), variant) == false {
			t.Fatalf("bad variant construction")
		}

		root, err := os.MkdirTemp("", "detscan")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		dir := filepath.Join(root, "internal", "tui", "sample")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(prefix+variant+suffix), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := Scan(context.Background(), Options{Root: root, Mode: Fast})
		if err != nil {
			t.Fatal(err)
		}
		wantLine := 1 + strings.Count(prefix, "\n")
		for _, m := range res.Matches {
			if m.Where == "content" && m.Target == "internal/tui/sample/f.txt" && m.Line == wantLine {
				return
			}
		}
		t.Fatalf("no match at line %d; matches=%v", wantLine, res.Matches)
	})
}
