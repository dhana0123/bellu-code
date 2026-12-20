package findings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Property 30: Source window stays within bounds, capped at 200 lines.
// **Validates: Requirements 17.1, 17.4**
func TestProperty30SourceWindowBounds(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 600).Draw(t, "n")
		start := rapid.IntRange(1, n).Draw(t, "start")
		end := rapid.IntRange(start, min(n, start+400)).Draw(t, "end")
		ctx := rapid.IntRange(0, 50).Draw(t, "ctx")
		lines := make([]string, n)
		for i := range lines {
			lines[i] = "l" + string(rune('a'+i%26))
		}
		w := window(lines, start, end, ctx)
		wantFirst := max(1, start-ctx)
		wantLast := min(n, end+ctx)
		if w.FirstLine != wantFirst {
			t.Fatalf("firstLine %d, want %d", w.FirstLine, wantFirst)
		}
		if len(w.Lines) > 200 {
			t.Fatalf("%d lines exceeds cap", len(w.Lines))
		}
		last := w.FirstLine + len(w.Lines) - 1
		if last > wantLast {
			t.Fatalf("last %d beyond %d", last, wantLast)
		}
		full := wantLast - wantFirst + 1
		if w.Truncated != (full > 200) {
			t.Fatalf("truncated=%v with full range %d", w.Truncated, full)
		}
		if !w.Truncated && last != wantLast {
			t.Fatalf("last %d, want %d", last, wantLast)
		}
		for i, l := range w.Lines {
			if l != lines[w.FirstLine-1+i] {
				t.Fatalf("line %d mismatch", i)
			}
		}
	})
}

// Property 31: Source path resolution never escapes the scan root.
// **Validates: Requirements 17.2**
func TestProperty31ResolveSourceConfined(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(root, "sub"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(root, "a.txt"), filepath.Join(root, "sub", "b.txt"), filepath.Join(outside, "secret.txt")} {
		if err := os.WriteFile(f, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"out-dir":  outside,
		"out-file": filepath.Join(outside, "secret.txt"),
		"in-link":  filepath.Join(root, "sub"),
		"dangling": filepath.Join(base, "missing"),
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skip("symlinks unavailable:", err)
		}
	}
	evalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	segs := []string{"..", ".", "sub", "a.txt", "b.txt", "secret.txt", "out-dir", "out-file", "in-link", "dangling", "root", "outside", "nope"}
	rapid.Check(t, func(t *rapid.T) {
		parts := rapid.SliceOfN(rapid.SampledFrom(segs), 1, 6).Draw(t, "parts")
		ref := strings.Join(parts, "/")
		if rapid.Bool().Draw(t, "absolute") {
			ref = filepath.Join(root, ref)
			if rapid.Bool().Draw(t, "viaBase") {
				ref = base + "/" + strings.TrimPrefix(ref, base)
			}
		}
		got, err := resolveSource(root, ref)
		if err != nil {
			return
		}
		real, err := filepath.EvalSymlinks(got)
		if err != nil {
			t.Fatalf("resolved %q does not evaluate: %v", got, err)
		}
		if !within(evalRoot, real) {
			t.Fatalf("ref %q escaped to %q", ref, real)
		}
	})
}
