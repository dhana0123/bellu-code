package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Requirements 15.1, 15.3, 15.4: non-test Go code must not reference the
// retired CVE host, the old "no database" message or the legacy checkout path.
func TestNoForbiddenStringsInGo(t *testing.T) {
	forbidden := []string{"cve.bellu.dev", "No CVE database installed", "/home/ubuntu/" + "bellucode"}
	root := filepath.Join("..", "..")
	var hits []string
	for _, dir := range []string{"internal", "cmd"} {
		base := filepath.Join(root, dir)
		if _, err := os.Stat(base); err != nil {
			continue
		}
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, s := range forbidden {
				if strings.Contains(string(b), s) {
					hits = append(hits, p+": "+s)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(hits) > 0 {
		t.Fatalf("forbidden strings found:\n%s", strings.Join(hits, "\n"))
	}
}
