package forbidden

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

type exFataler interface {
	Helper()
	Fatal(args ...any)
}

func exWrite(t exFataler, root, rel, body string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

// Feature: bellu-code-tui, Property 53: Scanner exit status follows the result
//
// **Validates: Requirements 18.4, 18.5, 18.12**
func TestProp53ExitStatusFollowsResult(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions not enforced for root")
	}
	termtest.Check(t, func(rt *rapid.T) {
		root, err := os.MkdirTemp("", "exit53")
		if err != nil {
			rt.Fatal(err)
		}
		defer os.RemoveAll(root)

		clean := rapid.IntRange(0, 4).Draw(rt, "clean")
		match := rapid.IntRange(0, 3).Draw(rt, "match")
		locked := rapid.IntRange(0, 3).Draw(rt, "locked")
		seps := []string{"", " ", "-", "_", " _- "}

		for i := 0; i < clean; i++ {
			body := rapid.StringMatching(`[a-z \n]{0,200}`).Draw(rt, "cleanBody")
			exWrite(rt, root, fmt.Sprintf("internal/tui/p/clean%d.go", i), body, 0o644)
		}
		for i := 0; i < match; i++ {
			v := Variant(rapid.SampledFrom(seps).Draw(rt, "sep"))
			exWrite(rt, root, fmt.Sprintf("internal/tui/p/hit%d.go", i), "pre\n"+v+"\npost\n", 0o644)
		}
		for i := 0; i < locked; i++ {
			exWrite(rt, root, fmt.Sprintf("internal/tui/p/locked%d.go", i), "x", 0)
		}

		res, err := Scan(context.Background(), Options{Root: root})
		if err != nil {
			rt.Fatal(err)
		}
		want := 0
		switch {
		case match > 0:
			want = 1
		case locked > 0:
			want = 2
		}
		if got := res.ExitCode(); got != want {
			rt.Fatalf("exit=%d want %d (clean=%d match=%d locked=%d)", got, want, clean, match, locked)
		}
		// Every unreadable target is reported with name and reason, and scanning continued.
		if len(res.Unreadable) != locked {
			rt.Fatalf("unreadable=%v want %d", res.Unreadable, locked)
		}
		for _, u := range res.Unreadable {
			if u.Target == "" || u.Reason == "" {
				rt.Fatalf("incomplete unreadable entry %+v", u)
			}
		}
		if len(res.Matches) != match {
			rt.Fatalf("matches=%v want %d", res.Matches, match)
		}
	})
}

// Requirement 18.13: 5,000 files / 100 MB in fast mode within 30 s. This
// extends the 1,000-file timing test in scan_test.go to the full target size.
func TestScanTimingFullTargetTree(t *testing.T) {
	if testing.Short() {
		t.Skip("large synthetic tree")
	}
	const files = 5000
	const perFile = 21000 // 5,000 files * 21,000 bytes = 105 MB (>= 100 MiB)
	root := t.TempDir()
	line := []byte("package x // filler text for scanning speed 0123456789\n")
	body := string(bytes.Repeat(line, perFile/len(line)+1))[:perFile]
	for i := 0; i < files; i++ {
		exWrite(t, root, fmt.Sprintf("internal/tui/p%d/d%d/f%d.go", i%50, i%7, i), body, 0o644)
	}
	start := time.Now()
	res, err := Scan(context.Background(), Options{Root: root})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != files || len(res.Matches) != 0 || len(res.Unreadable) != 0 {
		t.Fatalf("files=%d matches=%d unreadable=%d", res.Files, len(res.Matches), len(res.Unreadable))
	}
	if res.Bytes < 100<<20 {
		t.Fatalf("scanned %d bytes, want >= 100 MiB", res.Bytes)
	}
	if elapsed > 30*time.Second {
		t.Fatalf("scan took %v, limit 30s", elapsed)
	}
	t.Logf("scanned %d files, %d bytes in %v", res.Files, res.Bytes, elapsed)
}
