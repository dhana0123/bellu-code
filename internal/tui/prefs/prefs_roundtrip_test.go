package prefs

import (
	"encoding/json"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

func rtPrefs(t *rapid.T) Prefs {
	word := rapid.StringMatching(`[a-z][a-z0-9_.+-]{0,11}`)
	chord := rapid.StringMatching(`[a-z0-9+]{1,10}`)
	kb := rapid.MapOfN(word, rapid.SliceOfN(chord, 1, 3), 0, 4).Draw(t, "keybindings")
	nt := rapid.MapOfN(word, rapid.Bool(), 0, 4).Draw(t, "notifications")
	return Prefs{
		Theme:           word.Draw(t, "theme"),
		ThemeMode:       rapid.SampledFrom([]string{"light", "dark", "system"}).Draw(t, "mode"),
		Keybindings:     kb,
		Leader:          chord.Draw(t, "leader"),
		Mouse:           rapid.Bool().Draw(t, "mouse"),
		ScrollSpeed:     rapid.IntRange(1, 20).Draw(t, "scroll"),
		DiffLayout:      rapid.SampledFrom([]string{"unified", "split"}).Draw(t, "diff"),
		ToolOutputLines: rapid.IntRange(1, 1000).Draw(t, "lines"),
		Timestamps:      rapid.Bool().Draw(t, "ts"),
		Thinking:        rapid.Bool().Draw(t, "think"),
		Notifications:   nt,
		Ext:             extDefaults(),
	}
}

func rtViaJSON(t *rapid.T, m map[string]any) map[string]any {
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("json marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("json unmarshal: %v", err)
	}
	return out
}

// Feature: bellu-code-tui, Property 47: Preferences round-trip
// **Validates: Requirements 15.6**
func TestPreferencesRoundTrip(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		p := rtPrefs(t)
		s1 := Marshal(p)
		p2, w := Parse(s1)
		if len(w) != 0 {
			t.Fatalf("unexpected warnings: %v", w)
		}
		if !reflect.DeepEqual(p, p2) {
			t.Fatalf("parse(marshal(p)) != p:\n%#v\n%#v", p, p2)
		}
		s2 := Marshal(p2)
		if !reflect.DeepEqual(s1, s2) {
			t.Fatalf("serialize differs:\n%#v\n%#v", s1, s2)
		}
		// Through JSON encoding.
		j1 := rtViaJSON(t, s1)
		p3, w := Parse(j1)
		if len(w) != 0 {
			t.Fatalf("unexpected warnings after JSON: %v", w)
		}
		if !reflect.DeepEqual(p, p3) {
			t.Fatalf("JSON round-trip changed prefs:\n%#v\n%#v", p, p3)
		}
		if !reflect.DeepEqual(rtViaJSON(t, Marshal(p3)), j1) {
			t.Fatalf("JSON re-serialize differs")
		}
	})
}
