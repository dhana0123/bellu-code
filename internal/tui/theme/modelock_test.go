package theme

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func TestResolveModePref(t *testing.T) {
	cases := []struct {
		pref     string
		detected Mode
		want     Mode
	}{
		{"light", Dark, Light}, {"dark", Light, Dark},
		{"auto", Light, Light}, {"auto", Dark, Dark},
		{"system", Light, Light}, {"", Light, Light}, {"", "", Dark},
	}
	for _, c := range cases {
		if got := ResolveModePref(c.pref, c.detected); got != c.want {
			t.Errorf("ResolveModePref(%q,%q) = %q, want %q", c.pref, c.detected, got, c.want)
		}
	}
}

func TestLockedAndChoices(t *testing.T) {
	for pref, want := range map[string]bool{"light": true, "dark": true, "auto": false, "system": false, "": false} {
		if Locked(pref) != want {
			t.Errorf("Locked(%q) != %v", pref, want)
		}
	}
	ch := ModeChoices()
	if len(ch) != 3 || ch[0].Title != "Auto" || ch[1].Title != "Light" || ch[2].Title != "Dark" {
		t.Fatalf("choices %+v", ch)
	}
	for _, c := range ch {
		if _, err := ParseSetting(c.Stored); err != nil {
			t.Errorf("%s stores %q: %v", c.Title, c.Stored, err)
		}
	}
}

func TestLoadFailureText(t *testing.T) {
	f := LoadFailure{Name: "mine", Err: "bad hex"}
	if !strings.HasPrefix(f.Text(), "Failed to load theme: mine") || !strings.Contains(f.Text(), "bad hex") {
		t.Fatalf("text %q", f.Text())
	}
}

// Property: a locked preference ignores the detected mode; auto follows it.
func TestPropLockedModeIgnoresDetection(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		pref := rapid.SampledFrom([]string{"light", "dark", "auto", "system", ""}).Draw(t, "pref")
		det := rapid.SampledFrom([]Mode{Light, Dark}).Draw(t, "det")
		got := ResolveModePref(pref, det)
		switch pref {
		case "light":
			if got != Light {
				t.Fatal("light not kept")
			}
		case "dark":
			if got != Dark {
				t.Fatal("dark not kept")
			}
		default:
			if got != det {
				t.Fatalf("auto gave %s for %s", got, det)
			}
		}
	})
}
