package prefs

import (
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
)

// propKey describes one scalar preference for the precedence property.
type propKey struct {
	key, env   string
	validEnv   []string
	validCfg   []any
	invalidEnv []string
	invalidCfg []any
	get        func(Prefs) string
	def        string
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	}
	return ""
}

var propKeys = []propKey{
	{"scroll_speed", "BELLU_TUI_SCROLL_SPEED",
		[]string{"1", "7", "20"}, []any{1, 9, 20},
		[]string{"0", "21", "abc", "2.5"}, []any{0, 21, "5", true, 1.5},
		func(p Prefs) string { return strconv.Itoa(p.ScrollSpeed) }, "3"},
	{"tool_output_lines", "BELLU_TUI_TOOL_OUTPUT_LINES",
		[]string{"1", "200", "1000"}, []any{1, 300, 1000},
		[]string{"0", "1001", "x"}, []any{0, 1001, "7", false},
		func(p Prefs) string { return strconv.Itoa(p.ToolOutputLines) }, "50"},
	{"diff_layout", "BELLU_TUI_DIFF_LAYOUT",
		[]string{"unified", "split"}, []any{"unified", "split"},
		[]string{"wide", "Split"}, []any{"wide", 3, true},
		func(p Prefs) string { return p.DiffLayout }, "unified"},
	{"theme_mode", "BELLU_TUI_THEME_MODE",
		[]string{"light", "dark", "system"}, []any{"light", "dark", "system"},
		[]string{"automatic", "DARK"}, []any{"automatic", 1},
		func(p Prefs) string { return p.ThemeMode }, "system"},
	{"mouse", "BELLU_TUI_MOUSE",
		[]string{"true", "false", "on", "0"}, []any{true, false},
		[]string{"maybe", "2"}, []any{"yes", 1},
		func(p Prefs) string { return strconv.FormatBool(p.Mouse) }, "true"},
}

func envBool(s string) string {
	switch s {
	case "true", "on", "1", "yes":
		return "true"
	case "false", "off", "0", "no":
		return "false"
	}
	return s
}

// Feature: bellu-code-tui, Property 46: Preference precedence and validity
// **Validates: Requirements 15.2, 15.3, 15.4, 15.7**
func TestPropertyPreferencePrecedence(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		env := map[string]string{}
		section := map[string]any{}
		want := map[string]string{}
		wantWarn := map[string]int{}

		for _, k := range propKeys {
			// state: 0 absent, 1 valid, 2 invalid
			es := rapid.IntRange(0, 2).Draw(rt, k.key+"_env")
			cs := rapid.IntRange(0, 2).Draw(rt, k.key+"_cfg")
			eff := k.def
			envOK := false
			switch es {
			case 1:
				v := rapid.SampledFrom(k.validEnv).Draw(rt, k.key+"_envv")
				env[k.env] = v
				eff = v
				if k.key == "mouse" {
					eff = envBool(v)
				}
				envOK = true
			case 2:
				env[k.env] = rapid.SampledFrom(k.invalidEnv).Draw(rt, k.key+"_envi")
				wantWarn[k.env]++
			}
			if !envOK {
				switch cs {
				case 1:
					v := rapid.SampledFrom(k.validCfg).Draw(rt, k.key+"_cfgv")
					section[k.key] = v
					eff = str(v)
				case 2:
					section[k.key] = rapid.SampledFrom(k.invalidCfg).Draw(rt, k.key+"_cfgi")
					wantWarn[k.key]++
				}
			} else if cs != 0 {
				// Config is shadowed by a valid env value but still present.
				if cs == 1 {
					section[k.key] = k.validCfg[0]
				} else {
					section[k.key] = k.invalidCfg[0]
				}
			}
			want[k.key] = eff
		}

		nUnknown := rapid.IntRange(0, 4).Draw(rt, "unknown")
		for i := 0; i < nUnknown; i++ {
			section["zz_unknown_"+strconv.Itoa(i)] = rapid.SampledFrom([]any{1, "a", true}).Draw(rt, "uv")
			wantWarn["zz_unknown_"+strconv.Itoa(i)]++
		}

		p, warns := Load(section, func(k string) string { return env[k] })

		for _, k := range propKeys {
			if got := k.get(p); got != want[k.key] {
				rt.Fatalf("%s: got %q want %q (env=%q cfg=%v)", k.key, got, want[k.key], env[k.env], section[k.key])
			}
		}
		got := map[string]int{}
		for _, w := range warns {
			got[w.Key]++
		}
		for k, n := range wantWarn {
			if got[k] != n {
				rt.Fatalf("warnings for %q: got %d want %d (all: %v)", k, got[k], n, warns)
			}
		}
		for k := range got {
			if _, ok := wantWarn[k]; !ok {
				rt.Fatalf("unexpected warning for %q: %v", k, warns)
			}
		}
		// Unaffected keys keep defaults.
		d := Default()
		if p.Leader != d.Leader || p.Theme != d.Theme || p.Timestamps != d.Timestamps || p.Thinking != d.Thinking {
			rt.Fatalf("unrelated keys changed: %+v", p)
		}
	})
}
