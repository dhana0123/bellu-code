package composer

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// Feature: bellu-code-tui, Property 101: Directory completion derives from the Core paths
// **Validates: Requirements 22.75**
func TestDirRowsDeriveFromCorePaths(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		paths := rapid.SliceOfN(rapid.StringMatching(`[a-c]{1,2}(/[a-c]{1,2}){0,3}\.go`), 0, 20).Draw(t, "paths")
		query := rapid.StringMatching(`[a-c]{0,2}`).Draw(t, "query")
		rows := DirRows(paths, query)
		if len(rows) > MaxDirRows {
			t.Fatalf("%d rows", len(rows))
		}
		seen := map[string]bool{}
		for _, r := range rows {
			if seen[r] {
				t.Fatalf("repeated %q", r)
			}
			seen[r] = true
			if !strings.HasSuffix(r, "/") {
				t.Fatalf("%q lacks the slash", r)
			}
			anc := false
			for _, p := range paths {
				if strings.HasPrefix(p, r) {
					anc = true
				}
			}
			if !anc {
				t.Fatalf("%q is no ancestor of %v", r, paths)
			}
			segs := strings.Split(strings.TrimSuffix(r, "/"), "/")
			if !isSubsequence(query, segs[len(segs)-1]) {
				t.Fatalf("%q: last segment lacks query %q", r, query)
			}
		}
	})
}

func TestDirRowsExamples(t *testing.T) {
	paths := []string{"internal/tui/app/a.go", "internal/tui/composer/b.go", "main.go", "docs/x.md"}
	got := DirRows(paths, "com")
	if len(got) != 1 || got[0] != "internal/tui/composer/" {
		t.Fatalf("got %v", got)
	}
	if all := DirRows(paths, ""); len(all) != MaxDirRows || all[0] != "internal/" {
		t.Fatalf("empty query: %v", all)
	}
	if DirRows([]string{"main.go"}, "") != nil {
		t.Fatal("a root file has no directory row")
	}
}
