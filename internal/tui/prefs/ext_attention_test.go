package prefs

import "testing"

func TestAttentionDefaults(t *testing.T) {
	p, warns := Parse(nil)
	a := p.Attention()
	if len(warns) != 0 || a.Sound || a.Volume != 0.5 || a.When != AttentionBlurred {
		t.Fatalf("defaults %+v %v", a, warns)
	}
}

func TestAttentionReadsNestedAndFlatKeys(t *testing.T) {
	p, warns := Parse(map[string]any{"attention": map[string]any{"sound": true, "volume": 0.25, "when": "always"}})
	if len(warns) != 0 {
		t.Fatalf("warnings %v", warns)
	}
	if a := p.Attention(); !a.Sound || a.Volume != 0.25 || a.When != AttentionAlways {
		t.Fatalf("nested %+v", a)
	}
	p, warns = Parse(map[string]any{"attention.sound": true, "attention.when": "focused"})
	if a := p.Attention(); len(warns) != 0 || !a.Sound || a.When != AttentionFocused {
		t.Fatalf("flat %+v %v", a, warns)
	}
}

func TestAttentionInvalidValuesAreReportedAndKeepTheDefault(t *testing.T) {
	p, warns := Parse(map[string]any{"attention": map[string]any{"sound": "loud", "volume": 1.5, "when": "never"}})
	a := p.Attention()
	if a.Sound || a.Volume != DefaultAttentionVolume || a.When != AttentionBlurred {
		t.Fatalf("values %+v", a)
	}
	keys := map[string]bool{}
	for _, w := range warns {
		keys[w.Key] = true
	}
	for _, k := range []string{KeyAttentionSound, KeyAttentionVolume, KeyAttentionWhen} {
		if !keys[k] {
			t.Errorf("no warning for %s: %v", k, warns)
		}
	}
	if _, warns = Parse(map[string]any{"attention": map[string]any{"volume": -0.1}}); len(warns) != 1 {
		t.Fatalf("negative volume: %v", warns)
	}
}

func TestAttentionEnvOverridesTheFile(t *testing.T) {
	env := map[string]string{"BELLU_TUI_ATTENTION_SOUND": "true", "BELLU_TUI_ATTENTION_VOLUME": "2"}
	p, warns := Load(map[string]any{"attention": map[string]any{"volume": 0.75}}, func(k string) string { return env[k] })
	if a := p.Attention(); !a.Sound || a.Volume != 0.75 {
		t.Fatalf("%+v", a)
	}
	if len(warns) != 1 || warns[0].Key != "BELLU_TUI_ATTENTION_VOLUME" {
		t.Fatalf("warnings %v", warns)
	}
}

func TestAttentionMarshalRoundTrip(t *testing.T) {
	p, _ := Parse(map[string]any{"attention": map[string]any{"sound": true, "volume": 0.2, "when": "focused"}})
	q, warns := Parse(Marshal(p))
	if len(warns) != 0 || q.Attention() != p.Attention() {
		t.Fatalf("%+v vs %+v %v", q.Attention(), p.Attention(), warns)
	}
}

func TestAttentionMatches(t *testing.T) {
	for _, c := range []struct {
		when    string
		focused bool
		want    bool
	}{
		{AttentionBlurred, false, true}, {AttentionBlurred, true, false},
		{AttentionFocused, true, true}, {AttentionFocused, false, false},
		{AttentionAlways, true, true}, {AttentionAlways, false, true},
		{"", false, true}, {"", true, false},
	} {
		if got := (Attention{When: c.when}).Matches(c.focused); got != c.want {
			t.Errorf("%q focused=%v: %v", c.when, c.focused, got)
		}
	}
}
