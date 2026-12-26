package theme

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func totHex() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		return RGB{
			rapid.Uint8().Draw(t, "r"),
			rapid.Uint8().Draw(t, "g"),
			rapid.Uint8().Draw(t, "b"),
		}.Hex()
	})
}

// totSection overrides a random subset of the Bellu tokens of one mode with
// random hex, and a further random subset with references to tokens that were
// given hex values.
func totSection(t *rapid.T, mode Mode, names []string) map[string]any {
	ov := map[string]string{}
	var hexed []string
	for _, n := range names {
		if rapid.Bool().Draw(t, string(mode)+"-pick-"+n) {
			ov[n] = totHex().Draw(t, string(mode)+"-hex-"+n)
			hexed = append(hexed, n)
		}
	}
	if len(hexed) > 0 {
		for _, n := range names {
			if _, taken := ov[n]; taken || !rapid.Bool().Draw(t, string(mode)+"-ref-"+n) {
				continue
			}
			tgt := rapid.SampledFrom(hexed).Draw(t, string(mode)+"-tgt-"+n)
			ov[n] = "var(--" + tgt + ")"
		}
	}
	return map[string]any{"overrides": ov}
}

// Feature: bellu-code-tui, Property 5: Theme loading is total across depths
// Validates: Requirements 19.6, 2.8
func TestPropTotalLoadingAcrossDepths(tt *testing.T) {
	base, err := Bellu()
	if err != nil {
		tt.Fatal(err)
	}
	names := map[Mode][]string{}
	for _, m := range []Mode{Light, Dark} {
		for n := range base.Tokens[m] {
			names[m] = append(names[m], string(n))
		}
		sort.Strings(names[m])
	}
	dir := tt.TempDir()
	termtest.Check(tt, func(t *rapid.T) {
		data, err := json.Marshal(map[string]any{
			"name":  "tot",
			"light": totSection(t, Light, names[Light]),
			"dark":  totSection(t, Dark, names[Dark]),
		})
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "tot.json")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		th, err := LoadFile(p)
		if err != nil {
			t.Fatalf("load: %v\n%s", err, data)
		}
		for _, m := range []Mode{Light, Dark} {
			for _, n := range names[m] {
				for _, d := range []Depth{Truecolor, Color256, Color16} {
					c, err := th.ColorAt(m, Token(n), d)
					if err != nil {
						t.Fatalf("%s %s depth %d: %v", m, n, d, err)
					}
					if d != Truecolor {
						q, idx := Quantize(c, d)
						if q != c || idx < 0 {
							t.Fatalf("%s %s depth %d: %v is not a palette color", m, n, d, c)
						}
					}
				}
			}
		}
	})
}
