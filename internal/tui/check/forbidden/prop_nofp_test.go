package forbidden

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// nofpPiece draws a fragment of text that may be a near miss: either word
// alone, the words joined by characters outside the separator class, the
// words in reverse order, or plain noise.
func nofpPiece(t *rapid.T, label string) string {
	w1, w2 := Words()
	noise := rapid.StringMatching(`[a-zA-Z0-9 \t\n_.,;:/(){}=+*#-]{0,40}`).Draw(t, label+"-noise")
	switch rapid.IntRange(0, 6).Draw(t, label+"-kind") {
	case 0:
		return w1
	case 1:
		return strings.ToUpper(w2)
	case 2:
		other := rapid.StringMatching(`[a-zA-Z0-9.,:/]{1,5}`).Draw(t, label+"-other")
		return w1 + other + w2
	case 3:
		return w2 + rapid.SampledFrom([]string{"", " ", "-", "_"}).Draw(t, label+"-rsep") + w1
	case 4:
		return w1[:len(w1)-1] + " " + w2
	case 5:
		return w1 + string(rune(0x2022)) + w2
	}
	return noise
}

func nofpText(t *rapid.T, label string) string {
	n := rapid.IntRange(0, 12).Draw(t, label+"-n")
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(nofpPiece(t, label))
		b.WriteString(rapid.SampledFrom([]string{"", "\n", " ", ".", "x"}).Draw(t, label+"-join"))
	}
	return b.String()
}

// Feature: bellu-code-tui, Property 52: The forbidden-term scanner has no false positives
// **Validates: Requirements 18.11**
func TestProp52NoFalsePositives(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		re := Pattern()
		root, err := os.MkdirTemp("", "nofp")
		if err != nil {
			rt.Fatal(err)
		}
		defer os.RemoveAll(root)

		nfiles := rapid.IntRange(1, 4).Draw(rt, "files")
		for i := 0; i < nfiles; i++ {
			name := nofpText(rt, "name")
			name = strings.NewReplacer("/", "_", "\n", "_", "\t", "_", "\x00", "_").Replace(name)
			if len(name) > 60 {
				name = name[:60]
			}
			name = strings.Trim(name, " .")
			if name == "" {
				name = "f"
			}
			name = "n" + string(rune('a'+i)) + "_" + name
			dir := rapid.SampledFrom([]string{"internal/tui/sub", "docs/tui", "testdata/tui/a/b"}).Draw(rt, "dir")
			content := nofpText(rt, "content")
			if re.MatchString(name) || re.MatchString(dir+"/"+name) || re.MatchString(content) {
				rt.Skip("generated a variant")
			}
			p := filepath.Join(root, filepath.FromSlash(dir), name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				rt.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				rt.Skip("filesystem rejected generated name")
			}
		}
		res, err := Scan(context.Background(), Options{Root: root})
		if err != nil {
			rt.Fatal(err)
		}
		if len(res.Matches) != 0 || res.ExitCode() != 0 {
			rt.Fatalf("false positive: matches=%v unreadable=%v", res.Matches, res.Unreadable)
		}
	})
}
