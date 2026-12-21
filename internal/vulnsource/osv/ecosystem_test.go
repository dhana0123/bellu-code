package osv

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestEcosystemTablePinnedToRust reads osv_ecosystem from the Rust engine as
// data and requires the Go table to match it exactly.
func TestEcosystemTablePinnedToRust(t *testing.T) {
	path := filepath.Join("..", "..", "..", "bellu-scan", "crates", "bellu-scan-vuln", "src", "engine.rs")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?s)pub fn osv_ecosystem\(.*?\n\}\n`).Find(src)
	if fn == nil {
		t.Fatal("osv_ecosystem not found in engine.rs")
	}
	want := map[string]string{}
	for _, m := range regexp.MustCompile(`"([a-z]+)"\s*=>\s*"([A-Za-z.]+)"`).FindAllStringSubmatch(string(fn), -1) {
		want[m[1]] = m[2]
	}
	if len(want) == 0 {
		t.Fatal("no entries parsed from osv_ecosystem")
	}
	got := PurlTypes()
	if len(got) != len(want) {
		t.Fatalf("table size %d, rust %d: go=%v rust=%v", len(got), len(want), got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: go %q, rust %q", k, got[k], v)
		}
	}
}

func TestEcosystemLookup(t *testing.T) {
	if e, ok := Ecosystem("PyPI"); !ok || e != "PyPI" {
		t.Fatalf("got %q %v", e, ok)
	}
	if _, ok := Ecosystem("deb"); ok {
		t.Fatal("deb must be unsupported")
	}
}
