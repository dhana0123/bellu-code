package codegraph

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCacheRoundTripAndMisses(t *testing.T) {
	src := []byte("package a\n\nfunc F() { G() }\nfunc G() {}\n")
	sum := sha256.Sum256(src)
	sha := hex.EncodeToString(sum[:])
	res := Extract(LangGo, "a.go", src)

	c := NewCache(t.TempDir(), "repo1")
	if _, ok := c.Get(sha, LangGo, "a.go"); ok {
		t.Fatal("hit on empty cache")
	}
	if err := c.Put(sha, LangGo, res); err != nil {
		t.Fatal(err)
	}
	got, ok := c.Get(sha, LangGo, "b/other.go")
	if !ok {
		t.Fatal("miss after put")
	}
	if got.Path != "b/other.go" {
		t.Fatalf("path not restored: %q", got.Path)
	}
	got.Path = res.Path
	if !reflect.DeepEqual(got, res) {
		t.Fatalf("round trip differs:\n%+v\n%+v", got, res)
	}
	if _, ok := c.Get(sha, LangPython, "a.py"); ok {
		t.Fatal("other language must miss")
	}
	// Same content under another language gets its own entry and does not evict the first.
	pyRes := Extract(LangPython, "a.py", src)
	if err := c.Put(sha, LangPython, pyRes); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(sha, LangGo, "a.go"); !ok {
		t.Fatal("python Put evicted go entry")
	}
	if _, ok := c.Get(sha, LangPython, "a.py"); !ok {
		t.Fatal("python entry missing")
	}
	os.Remove(filepath.Join(c.Dir(), sha+".python.json"))

	file := filepath.Join(c.Dir(), sha+".go.json")
	data, _ := os.ReadFile(file)
	for _, old := range []string{`"format":1`, `"extractor":"` + ExtractorVersion + `"`} {
		if !strings.Contains(string(data), old) {
			t.Fatalf("entry lacks %s: %s", old, data)
		}
		bad := strings.Replace(string(data), old, strings.Replace(old, "1", "9", 1), 1)
		os.WriteFile(file, []byte(bad), 0o644)
		if _, ok := c.Get(sha, LangGo, "a.go"); ok {
			t.Fatalf("version mismatch %s must miss", old)
		}
	}
	os.WriteFile(file, []byte("{not json"), 0o644)
	if _, ok := c.Get(sha, LangGo, "a.go"); ok {
		t.Fatal("corrupt entry must miss")
	}
	if err := c.Put(sha, LangGo, res); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(sha, LangGo, "a.go"); !ok {
		t.Fatal("overwrite of corrupt entry failed")
	}
	entries, _ := os.ReadDir(c.Dir())
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestCacheRejectsBadKey(t *testing.T) {
	c := NewCache(t.TempDir(), "r")
	if err := c.Put("../evil", LangGo, FileResult{}); err == nil {
		t.Fatal("expected error for non-hex key")
	}
	if _, ok := c.Get("../evil", LangGo, "x"); ok {
		t.Fatal("non-hex key must miss")
	}
	good := strings.Repeat("a", 64)
	if err := c.Put(good, Lang("../x"), FileResult{}); err == nil {
		t.Fatal("expected error for unsafe language")
	}
	if _, ok := c.Get(good, Lang("a/b"), "x"); ok {
		t.Fatal("unsafe language must miss")
	}
}
