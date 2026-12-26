package theme

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// invBadHex draws a string that is not a valid hex color.
func invBadHex() *rapid.Generator[string] {
	return rapid.OneOf(
		// '#' followed by at least one non-hex character
		rapid.Custom(func(t *rapid.T) string {
			body := rapid.StringOfN(rapid.RuneFrom([]rune("ghijklmnopqrstuvwxyzGHXYZ!@ -_")), 1, 8, -1).Draw(t, "body")
			return "#" + body
		}),
		// '#' followed by hex digits of an unsupported length
		rapid.Custom(func(t *rapid.T) string {
			n := rapid.SampledFrom([]int{0, 1, 2, 4, 5, 7, 9, 10, 12}).Draw(t, "n")
			return "#" + rapid.StringOfN(rapid.RuneFrom([]rune("0123456789abcdefABCDEF")), n, n, -1).Draw(t, "digits")
		}),
		// not a color at all
		rapid.SampledFrom([]string{"red", "notacolor", "123456", "rgb(1,2,3)", ""}),
	)
}

// invFile draws an invalid custom theme: it writes it under dir and returns its path.
func invFile(t *rapid.T, dir string) string {
	name := rapid.StringMatching(`[a-z]{3,10}`).Draw(t, "name") + ".json"
	path := filepath.Join(dir, name)
	switch rapid.IntRange(0, 3).Draw(t, "kind") {
	case 0: // unreadable: missing file
		return path
	case 1: // unreadable: a directory where a file is expected
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	case 2: // invalid JSON
		junk := rapid.SampledFrom([]string{"", "{", "not json", "{\"name\": }", "[1,2", "{\"dark\": {\"palette\": {\"a\": \"#fff\"}", "\x00\x01"}).Draw(t, "junk")
		if err := os.WriteFile(path, []byte(junk), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// invalid hex token value
	mode := rapid.SampledFrom([]string{"light", "dark"}).Draw(t, "mode")
	key := rapid.StringMatching(`[a-z][a-z0-9]{0,8}`).Draw(t, "key")
	doc := map[string]any{
		"name": "inv",
		mode:   map[string]any{"palette": map[string]string{key: invBadHexDraw(t)}},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func invBadHexDraw(t *rapid.T) string { return invBadHex().Draw(t, "badhex") }

// Feature: bellu-code-tui, Property 6: Invalid custom themes never replace the active theme
// Validates: Requirements 2.11
func TestPropInvalidCustomThemes(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		dir, err := os.MkdirTemp("", "invtheme")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)

		a, err := NewActive()
		if err != nil {
			t.Fatal(err)
		}
		before := a.Theme()
		path := invFile(t, dir)

		err = a.Use(path)
		if err == nil {
			t.Fatalf("Use(%q) succeeded for an invalid theme", path)
		}
		if a.Theme() != before {
			t.Fatalf("active theme changed after failed Use(%q)", path)
		}
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("error does not name the file %q: %v", path, err)
		}
	})
}
