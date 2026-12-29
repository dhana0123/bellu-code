package theme

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

type parityFixture struct {
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark"`
}

func ppLoad(t testing.TB) (*Theme, map[Mode]map[string]string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "fixtures", "theme-resolved.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f parityFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	th, err := Bellu()
	if err != nil {
		t.Fatal(err)
	}
	return th, map[Mode]map[string]string{Light: f.Light, Dark: f.Dark}
}

func ppCheck(th *Theme, m Mode, tok, want string) string {
	got, err := th.ColorAt(m, Token(tok), Truecolor)
	if err != nil {
		return string(m) + " " + tok + ": " + err.Error()
	}
	// Deviation: in dark mode the TUI draws Bellu red text and lines with the
	// Web_App text accent (v2-text-text-accent, brand-500 #FF7F5E), so orange
	// text does not read as red on a dark terminal. Fills use BrandFill.
	if m == Dark && strings.EqualFold(want, BrandFill.Hex()) && got == BrandTextOnDark {
		return ""
	}
	if got.Hex() != want {
		return string(m) + " " + tok + ": got " + got.Hex() + " want " + want
	}
	return ""
}

// Feature: bellu-code-tui, Property 3: Truecolor theme parity with the Web_App
// Validates: Requirements 2.14
func TestPropTruecolorParitySampled(tt *testing.T) {
	th, fx := ppLoad(tt)
	type pair struct {
		m   Mode
		tok string
	}
	var pairs []pair
	for _, m := range []Mode{Light, Dark} {
		toks := make([]string, 0, len(fx[m]))
		for k := range fx[m] {
			toks = append(toks, k)
		}
		sort.Strings(toks)
		for _, k := range toks {
			pairs = append(pairs, pair{m, k})
		}
	}
	termtest.Check(tt, func(t *rapid.T) {
		p := rapid.SampledFrom(pairs).Draw(t, "pair")
		if msg := ppCheck(th, p.m, p.tok, fx[p.m][p.tok]); msg != "" {
			t.Fatal(msg)
		}
	})
}

// Feature: bellu-code-tui, Property 3: Truecolor theme parity with the Web_App
// Validates: Requirements 2.14
func TestPropTruecolorParityExhaustive(tt *testing.T) {
	th, fx := ppLoad(tt)
	for _, m := range []Mode{Light, Dark} {
		if len(fx[m]) == 0 {
			tt.Fatalf("fixture has no %s tokens", m)
		}
		for tok, want := range fx[m] {
			if msg := ppCheck(th, m, tok, want); msg != "" {
				tt.Error(msg)
			}
		}
	}
}
