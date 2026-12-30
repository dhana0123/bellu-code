package forbidden

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var seps = []string{"", " ", "-", "_", "  ", "- _", "\t"}

func repoRoot(t *testing.T) string {
	t.Helper()
	d, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		p := filepath.Dir(d)
		if p == d {
			t.Fatal("go.mod not found")
		}
		d = p
	}
}

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPatternVariants(t *testing.T) {
	re := Pattern()
	for _, sep := range seps {
		for _, v := range []string{Variant(sep), strings.ToUpper(Variant(sep)), titleCase(Variant(sep))} {
			if !re.MatchString("pre " + v + " post") {
				t.Errorf("no match for %q", v)
			}
		}
	}
	a, b := Words()
	if re.MatchString(a+"x"+b) || re.MatchString(b+a) || re.MatchString("clean text") {
		t.Error("false positive")
	}
}

func TestScanReaderBoundaries(t *testing.T) {
	v := Variant(strings.Repeat(" ", 50))
	for _, chunk := range []int{7, 64, 1000, chunkSize} {
		for _, pos := range []int{0, 1, chunk - 3, chunk, chunk + 5, 3*chunk - 2} {
			if pos < 0 {
				continue
			}
			s := strings.Repeat("x\n", pos/2) + strings.Repeat("y", pos%2) + v + "\nz"
			hits, err := scanStream(strings.NewReader(s), chunk)
			if err != nil {
				t.Fatal(err)
			}
			wantLine := 1 + strings.Count(s[:strings.Index(s, v)], "\n")
			if len(hits) != 1 || hits[0].Line != wantLine || hits[0].Offset != int64(strings.Index(s, v)) {
				t.Fatalf("chunk=%d pos=%d hits=%v want line %d", chunk, pos, hits, wantLine)
			}
		}
	}
}

func TestScanTree(t *testing.T) {
	root := t.TempDir()
	write(t, root, "internal/tui/a/clean.go", "package a\n")
	write(t, root, "internal/tui/a/hit.go", "line1\nline2 "+Variant("_")+"\n")
	write(t, root, "internal/tui/"+Variant("-")+"/f.go", "package x\n")
	write(t, root, "internal/tui/a/"+Variant("")+".txt", "ok")
	write(t, root, "go.mod", "module x // "+Variant(" ")+"\n")
	write(t, root, "go.sum", Variant("")+"\n")
	write(t, root, "internal/tui/vendor/m/LICENSE", Variant("")+"\n")
	write(t, root, "internal/tui/vendor/m/code.go", Variant("")+"\n")
	write(t, root, "elsewhere/x.go", Variant("")+"\n")
	res, err := Scan(context.Background(), Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, m := range res.Matches {
		got[m.String()] = true
	}
	want := []string{
		"internal/tui/a/hit.go:2",
		"internal/tui/" + Variant("-") + " (name)",
		"internal/tui/a/" + Variant("") + ".txt (name)",
		"go.mod:1",
		"internal/tui/vendor/m/code.go:1",
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing %q in %v", w, got)
		}
	}
	for k := range got {
		if strings.HasPrefix(k, "go.sum") || strings.Contains(k, "LICENSE") || strings.HasPrefix(k, "elsewhere") || strings.HasPrefix(k, "internal/tui/a/clean") {
			t.Errorf("unexpected %q", k)
		}
	}
	if res.ExitCode() != 1 {
		t.Errorf("exit %d", res.ExitCode())
	}
}

func TestScanCleanAndUnreadable(t *testing.T) {
	root := t.TempDir()
	write(t, root, "internal/tui/a/ok.go", "package a\n")
	res, err := Scan(context.Background(), Options{Root: root})
	if err != nil || res.ExitCode() != 0 || res.Files != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if os.Geteuid() == 0 {
		t.Skip("permissions not enforced for root")
	}
	write(t, root, "internal/tui/a/locked.go", "x")
	write(t, root, "internal/tui/a/z.go", Variant("")+"\n")
	if err := os.Chmod(filepath.Join(root, "internal/tui/a/locked.go"), 0); err != nil {
		t.Fatal(err)
	}
	res, _ = Scan(context.Background(), Options{Root: root})
	if len(res.Unreadable) != 1 || res.Unreadable[0].Target != "internal/tui/a/locked.go" || res.Unreadable[0].Reason == "" {
		t.Fatalf("unreadable=%v", res.Unreadable)
	}
	if len(res.Matches) != 1 || res.ExitCode() != 1 {
		t.Fatalf("matches=%v exit=%d", res.Matches, res.ExitCode())
	}
	os.Remove(filepath.Join(root, "internal/tui/a/z.go"))
	res, _ = Scan(context.Background(), Options{Root: root})
	if res.ExitCode() != 2 {
		t.Fatalf("exit %d", res.ExitCode())
	}
}

func TestScopeCoversTUIDirs(t *testing.T) {
	root := repoRoot(t)
	ents, err := os.ReadDir(filepath.Join(root, "internal", "tui"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() && !InScope(DefaultScope, "internal/tui/"+e.Name()+"/file.go") {
			t.Errorf("internal/tui/%s is not covered by a scope glob", e.Name())
		}
	}
	for _, p := range []string{"go.mod", "cmd/bellu/tui_x.go", "tools/tuicheck/main.go", "testdata/tui/a/b", "docs/tui/x.md", ".github/workflows/ci.yml", "Makefile"} {
		if !InScope(DefaultScope, p) {
			t.Errorf("%s not in scope", p)
		}
	}
	if InScope(DefaultScope, "internal/core/x.go") {
		t.Error("core in scope")
	}
}

func TestSelfScanZeroMatches(t *testing.T) {
	root := repoRoot(t)
	res, err := Scan(context.Background(), Options{Root: root, Scope: []string{"internal/tui/check/forbidden/**"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Files == 0 || len(res.Matches) != 0 || len(res.Unreadable) != 0 {
		t.Fatalf("files=%d matches=%v unreadable=%v", res.Files, res.Matches, res.Unreadable)
	}
}

func TestScanLargeTreeTiming(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	root := t.TempDir()
	body := bytes.Repeat([]byte("package x // filler text for scanning speed\n"), 20<<10/44*5) // ~100 KiB
	for i := 0; i < 1000; i++ {
		write(t, root, filepath.ToSlash(filepath.Join("internal/tui/p", string(rune('a'+i%26)), strings.Repeat("d", i%7), "f"+itoa(i)+".go")), string(body))
	}
	res, err := Scan(context.Background(), Options{Root: root})
	if err != nil || len(res.Matches) != 0 || res.Files != 1000 {
		t.Fatalf("res files=%d matches=%d err=%v", res.Files, len(res.Matches), err)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for ; i > 0; i /= 10 {
		s = string(rune('0'+i%10)) + s
	}
	return s
}
