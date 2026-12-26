package theme

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

var ncSGR = regexp.MustCompile("\x1b\\[([0-9;]*)m")

var ncRoles = []Role{RoleFocus, RoleSelection, RoleDiffAdd, RoleDiffDelete, RoleError}

func ncIsColor(n int) bool {
	return (n >= 30 && n <= 39) || (n >= 40 && n <= 49) || (n >= 90 && n <= 97) || (n >= 100 && n <= 107)
}

func ncText() *rapid.Generator[string] {
	// Printable text without ESC so every SGR in the output comes from Paint.
	return rapid.StringMatching(`[ -~]{0,24}`)
}

// Feature: bellu-code-tui, Property 7: NO_COLOR output contains no color escape sequences
// Validates: Requirements 2.13
func TestPropNoColorOutput(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		role := rapid.SampledFrom(ncRoles).Draw(t, "role")
		text := ncText().Draw(t, "text")
		p := Profile{NoColor: true}
		out := p.Paint(role, text)

		hasAttr := false
		for _, m := range ncSGR.FindAllStringSubmatch(out, -1) {
			if m[1] == "" {
				continue
			}
			for _, f := range strings.Split(m[1], ";") {
				n, err := strconv.Atoi(f)
				if err != nil {
					t.Fatalf("non-numeric SGR param %q in %q", f, out)
				}
				if ncIsColor(n) {
					t.Fatalf("color SGR %d in %q", n, out)
				}
				if n == AttrBold || n == AttrUnderline || n == AttrReverse {
					hasAttr = true
				}
			}
		}
		// Stripping escapes must leave the symbol plus the original text.
		plain := ncSGR.ReplaceAllString(out, "")
		_, sym := Attrs(role)
		if plain != sym+text {
			t.Fatalf("plain %q, want %q", plain, sym+text)
		}
		if !hasAttr && sym == "" {
			t.Fatalf("role %d not distinguished by attribute or symbol: %q", role, out)
		}
		if out == text {
			t.Fatalf("role %d output equals plain text", role)
		}

		// Roles must differ from each other for the same text.
		other := rapid.SampledFrom(ncRoles).Draw(t, "other")
		if other != role && p.Paint(other, text) == out {
			t.Fatalf("roles %d and %d render identically: %q", role, other, out)
		}
	})
}
