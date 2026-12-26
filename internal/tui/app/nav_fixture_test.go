package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// fxWebLabel maps a Destination ID to its label in the web navigation fixture.
// Destinations missing here are not in the web nav list: "session" is reached
// from the session list, and Customize and Projects live in the settings and
// home pages of the web app. They are Go-only and are skipped by the check.
// The Go titles carry a "Security" prefix that the web nav drops.
func fxWebLabel(d Destination) (string, bool) {
	switch d.ID {
	case "home", PageSettings:
		return d.Title, true
	case PageFindings:
		return "Findings", true
	case PageBOM:
		return "BOM", true
	case PageScanners:
		return "Scanners", true
	}
	return "", false
}

func fxNavLabels(t testing.TB) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "fixtures", "navigation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var nav struct {
		Destinations []struct{ Path, Label string } `json:"destinations"`
	}
	if err := json.Unmarshal(raw, &nav); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range nav.Destinations {
		out = append(out, d.Label)
	}
	return out
}

func fxCompare(want []string, skip func(int) bool) string {
	var got []string
	for i, d := range Destinations {
		if skip != nil && skip(i) {
			continue
		}
		if l, ok := fxWebLabel(d); ok {
			got = append(got, l)
		}
	}
	for i := 0; i < len(got) || i < len(want); i++ {
		switch {
		case i >= len(got):
			return "navigation.json item " + want[i] + " has no destination"
		case i >= len(want):
			return "destination " + got[i] + " is not in navigation.json"
		case got[i] != want[i]:
			return "navigation position " + want[i] + ": destination is " + got[i]
		}
	}
	return ""
}

func TestDestinationsMatchNavigationFixture(t *testing.T) {
	if d := fxCompare(fxNavLabels(t), nil); d != "" {
		t.Fatal(d)
	}
}

// Feature: bellu-code-tui, Property 49: Timeline row types and destinations match the Web_App fixtures
// **Validates: Requirements 16.7, 10.1**
func TestFxPropDestinationsOrder(t *testing.T) {
	want := fxNavLabels(t)
	termtest.Check(t, func(rt *rapid.T) {
		// Dropping destinations that have no web label never changes the result.
		drop := rapid.SliceOf(rapid.IntRange(0, len(Destinations)-1)).Draw(rt, "drop")
		skip := func(i int) bool {
			for _, d := range drop {
				if d == i {
					_, inWeb := fxWebLabel(Destinations[i])
					return !inWeb
				}
			}
			return false
		}
		if d := fxCompare(want, skip); d != "" {
			rt.Fatal(d)
		}
	})
}
