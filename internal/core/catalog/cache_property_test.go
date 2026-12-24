package catalog

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	catalogdata "github.com/dhana0123/bellu-code/catalog"
)

// Feature: opencode-parity-gaps, Property 1: Corrupt cache falls back to bundled
//
// **Validates: Requirements 1.5**

const propURL = "https://example.test/api.json"

func assertBundled(t *rapid.T, dir string) {
	c, err := New(Options{URL: propURL, CacheDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	want, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	if c.Remote() {
		t.Fatal("corrupt cache served as remote")
	}
	if !reflect.DeepEqual(c.Snapshot(), want) {
		t.Fatal("snapshot differs from bundled")
	}
}

func TestProperty1_NonMatchingDigestFallsBack(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dir, err := os.MkdirTemp("", "cat")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		body := rapid.SliceOf(rapid.Byte()).Draw(t, "body")
		// A valid-looking meta whose digest cannot match the body.
		meta := `{"url":"` + propURL + `","digest":"` + digestOf(append([]byte("x"), body...)) + `"}`
		if err := os.WriteFile(filepath.Join(dir, cacheBodyFile), body, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, cacheMetaFile), []byte(meta), 0o600); err != nil {
			t.Fatal(err)
		}
		assertBundled(t, dir)
	})
}

func TestProperty1_CorruptedValidCacheFallsBack(t *testing.T) {
	valid := catalogdata.Snapshot
	rapid.Check(t, func(t *rapid.T) {
		dir, err := os.MkdirTemp("", "cat")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		if err := (diskCache{dir: dir}).Store(cached{URL: propURL, Body: valid}); err != nil {
			t.Fatal(err)
		}
		bodyPath := filepath.Join(dir, cacheBodyFile)
		metaPath := filepath.Join(dir, cacheMetaFile)
		switch rapid.IntRange(0, 2).Draw(t, "kind") {
		case 0: // truncate the body
			n := rapid.IntRange(0, len(valid)-1).Draw(t, "n")
			if err := os.WriteFile(bodyPath, valid[:n], 0o600); err != nil {
				t.Fatal(err)
			}
		case 1: // flip bytes in the body
			b := append([]byte(nil), valid...)
			flips := rapid.IntRange(1, 8).Draw(t, "flips")
			for i := 0; i < flips; i++ {
				b[rapid.IntRange(0, len(b)-1).Draw(t, "pos")] ^= byte(rapid.IntRange(1, 255).Draw(t, "mask"))
			}
			// Repeated flips could cancel out; skip the identical case.
			if digestOf(b) == digestOf(valid) {
				t.Skip()
			}
			if err := os.WriteFile(bodyPath, b, 0o600); err != nil {
				t.Fatal(err)
			}
		default: // garbage meta
			g := rapid.SliceOf(rapid.Byte()).Draw(t, "garbage")
			if err := os.WriteFile(metaPath, g, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		assertBundled(t, dir)
	})
}
