package theme

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func resHex() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		return RGB{
			rapid.Uint8().Draw(t, "r"),
			rapid.Uint8().Draw(t, "g"),
			rapid.Uint8().Draw(t, "b"),
		}.Hex()
	})
}

func resWant(t *rapid.T, hex string) RGB {
	c, err := ParseHex(hex)
	if err != nil {
		t.Fatalf("bad generated hex %q: %v", hex, err)
	}
	return RGB{c.r, c.g, c.b}
}

// Feature: bellu-code-tui, Property 2: Theme resolution applies overrides over base and resolves every reference
// Validates: Requirements 2.1, 2.10
func TestPropResolveOverridesAndReferences(tt *testing.T) {
	termtest.Check(tt, func(t *rapid.T) {
		palette := map[string]string{}
		overrides := map[string]string{}
		v2 := map[string]string{}
		want := map[string]RGB{}

		np := rapid.IntRange(1, 8).Draw(t, "nPalette")
		for i := 0; i < np; i++ {
			n := fmt.Sprintf("p%d", i)
			h := resHex().Draw(t, n)
			palette[n] = h
			want[n] = resWant(t, h)
		}
		// Overrides replace some palette tokens and add new ones.
		for i := 0; i < np; i++ {
			if rapid.Bool().Draw(t, "overridePalette") {
				n := fmt.Sprintf("p%d", i)
				h := resHex().Draw(t, "ov")
				overrides[n] = h
				want[n] = resWant(t, h)
			}
		}
		for i, k := 0, rapid.IntRange(0, 4).Draw(t, "nOnly"); i < k; i++ {
			n := fmt.Sprintf("o%d", i)
			h := resHex().Draw(t, n)
			overrides[n] = h
			want[n] = resWant(t, h)
		}
		// Acyclic chains: each reference points at an earlier token.
		order := make([]string, 0, len(want))
		for n := range want {
			order = append(order, n)
		}
		sort.Strings(order)
		for i, k := 0, rapid.IntRange(0, 10).Draw(t, "nRefs"); i < k; i++ {
			target := rapid.SampledFrom(order).Draw(t, "target")
			n := fmt.Sprintf("r%d", i)
			ref := "var(--" + target + ")"
			if rapid.Bool().Draw(t, "inV2") {
				v2[n] = ref
			} else {
				overrides[n] = ref
			}
			want[n] = want[target]
			order = append(order, n)
		}

		got, err := ResolveMode(palette, overrides, v2)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(got) != len(want) {
			t.Fatalf("token count: got %d want %d", len(got), len(want))
		}
		for n, w := range want {
			if g, ok := got[Token(n)]; !ok || g != w {
				t.Fatalf("token %s: got %v (present=%v) want %v", n, g, ok, w)
			}
		}
	})
}

// Feature: bellu-code-tui, Property 2: Theme resolution applies overrides over base and resolves every reference
// Validates: Requirements 2.1, 2.10
func TestPropResolveMissingTokensTakeBellu(tt *testing.T) {
	// Missing tokens take the values of the Bellu theme file. Bellu() also
	// draws dark primary text with the text accent; custom files do not.
	raw, err := Parse(belluJSON)
	if err != nil {
		tt.Fatal(err)
	}
	base, err := Resolve(raw)
	if err != nil {
		tt.Fatal(err)
	}
	dir := tt.TempDir()
	termtest.Check(tt, func(t *rapid.T) {
		section := func(mode string) (map[string]any, map[string]RGB) {
			pal := map[string]string{}
			ov := map[string]string{}
			exp := map[string]RGB{}
			for i, k := 0, rapid.IntRange(0, 5).Draw(t, mode+"n"); i < k; i++ {
				n := fmt.Sprintf("res-%d", i)
				h := resHex().Draw(t, n)
				pal[n] = h
				exp[n] = resWant(t, h)
			}
			if rapid.Bool().Draw(t, mode+"ref") {
				var names []string
				for n := range base.Tokens[Mode(mode)] {
					names = append(names, string(n))
				}
				sort.Strings(names)
				tgt := rapid.SampledFrom(names).Draw(t, mode+"tgt")
				ov["res-ref"] = "var(--" + tgt + ")"
				exp["res-ref"] = base.Tokens[Mode(mode)][Token(tgt)]
			}
			return map[string]any{"palette": pal, "overrides": ov}, exp
		}
		l, le := section("light")
		d, de := section("dark")
		data, _ := json.Marshal(map[string]any{"name": "res", "light": l, "dark": d})
		p := filepath.Join(dir, "res.json")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		th, err := LoadFile(p)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		for m, exp := range map[Mode]map[string]RGB{Light: le, Dark: de} {
			for n, w := range exp {
				if g := th.Tokens[m][Token(n)]; g != w {
					t.Fatalf("%s %s: got %v want %v", m, n, g, w)
				}
			}
			for n, w := range base.Tokens[m] {
				if g, ok := th.Tokens[m][n]; !ok || g != w {
					t.Fatalf("%s missing token %s: got %v (present=%v) want Bellu %v", m, n, g, ok, w)
				}
			}
		}
	})
}
