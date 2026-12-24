package agent

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// oracleRule is one OpenCode optimize.ts rule outcome.
type oracleRule struct {
	name string
	mode PromptMode
}

var oracleAstra = regexp.MustCompile(`gpt-(\d)(?:[.-]?(\d+))?-astra\b`)

// oracleRules mirrors optimize.ts rule by rule, in order.
func oracleRules(id, name, family string) []oracleRule {
	l := strings.ToLower(id)
	var out []oracleRule
	// OpenAI
	switch {
	case strings.Contains(l, "gpt-astra-latest"):
		out = append(out, oracleRule{"gpt-astra-6.3", ModeOverride})
	case anyContains(l, "gpt-6.2", "gpt-6-2", "gpt-62", "gpt-latest", "gpt-sol-latest", "gpt-terra-latest"):
		out = append(out, oracleRule{"gpt-6.2", ModeOverride})
	case !strings.Contains(l, "gpt"):
	case !strings.Contains(l, "astra"):
		out = append(out, oracleRule{"gpt", ModeOverride})
	default:
		m := oracleAstra.FindStringSubmatch(l)
		if m == nil {
			out = append(out, oracleRule{"gpt-astra", ModeOverride})
			break
		}
		major, _ := strconv.Atoi(m[1])
		minor := 0
		if m[2] != "" {
			minor, _ = strconv.Atoi(m[2])
		}
		if major > 6 || (major == 6 && minor >= 3) {
			out = append(out, oracleRule{"gpt-astra-6.3", ModeOverride})
		} else {
			out = append(out, oracleRule{"gpt-astra", ModeOverride})
		}
	}
	if strings.Contains(l, "claude") {
		out = append(out, oracleRule{"anthropic", ModeAppend})
	}
	if strings.Contains(l, "trinity") {
		out = append(out, oracleRule{"trinity", ModeOverride})
	}
	if strings.Contains(l, "muse-ember") {
		out = append(out, oracleRule{"meta-ember", ModeAfterFirstLine})
	}
	if strings.Contains(l, "muse") {
		out = append(out, oracleRule{"meta", ModeAppend})
	}
	if f := strings.ToLower(family); f != "" {
		if strings.HasPrefix(f, "kimi") {
			out = append(out, oracleRule{"kimi", ModeAppend})
		}
	} else if strings.Contains(strings.ToLower(id+" "+name), "kimi") {
		out = append(out, oracleRule{"kimi", ModeAppend})
	}
	return out
}

func anyContains(s string, subs ...string) bool {
	for _, p := range subs {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

var fragments = []string{"gpt", "gpt-6.2", "gpt-6-2", "gpt-62", "gpt-latest", "gpt-sol-latest",
	"gpt-terra-latest", "gpt-astra-latest", "gpt-5-astra", "gpt-6.3-astra", "gpt-7-astra", "gpt-6-astra",
	"astra", "claude", "trinity", "muse", "muse-ember", "kimi", "kimiko", "-", "/", "x1", "4.5"}

func randomCase(t *rapid.T, s string, label string) string {
	var b strings.Builder
	for i, r := range s {
		if rapid.Bool().Draw(t, label+strconv.Itoa(i)) {
			b.WriteString(strings.ToUpper(string(r)))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func genModelID(t *rapid.T) string {
	parts := rapid.SliceOfN(rapid.SampledFrom(fragments), 0, 3).Draw(t, "fragments")
	id := strings.Join(parts, rapid.SampledFrom([]string{"", "-", "/"}).Draw(t, "sep"))
	if rapid.Bool().Draw(t, "random") {
		id += rapid.StringMatching(`[a-z0-9.-]{0,6}`).Draw(t, "rand")
	}
	return randomCase(t, id, "case")
}

// Feature: opencode-parity-gaps, Property 3: Family prompt selection
//
// **Validates: Requirements 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9**
func TestPropertyFamilyPromptSelection(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := genModelID(t)
		name := rapid.SampledFrom([]string{"", "Kimi K2", "GPT thing", "other"}).Draw(t, "name")
		family := rapid.SampledFrom([]string{"", "kimi", "Kimi-Code", "kimi-pro", "kimiko", "gpt", "claude", "llama"}).Draw(t, "family")
		want := oracleRules(id, name, family)
		got := SelectFamilyPrompts(ModelMatch{ID: id, Name: name, Family: family})
		if len(got) != len(want) {
			t.Fatalf("id=%q name=%q family=%q: got %d prompts, want %d (%v)", id, name, family, len(got), len(want), want)
		}
		for i := range want {
			if got[i].Name != want[i].name || got[i].Mode != want[i].mode || got[i].Text != familyText(want[i].name) {
				t.Fatalf("id=%q name=%q family=%q rule %d: got %s/%d, want %s/%d", id, name, family, i, got[i].Name, got[i].Mode, want[i].name, want[i].mode)
			}
		}
		text, mode, ok := SelectFamilyPrompt(ModelMatch{ID: id, Name: name, Family: family})
		if ok != (len(want) > 0) || (ok && (text != familyText(want[0].name) || mode != want[0].mode)) {
			t.Fatalf("SelectFamilyPrompt disagrees with oracle for id=%q", id)
		}
		// Applying every rule equals folding the oracle's combine.
		base := "Head line\n\nBody text"
		exp := base
		for _, r := range want {
			exp = oracleCombine(exp, familyText(r.name), r.mode)
		}
		// Plain base has no secure section, so no re-append happens.
		if g := ApplyFamilyPrompts(base, ModelMatch{ID: id, Name: name, Family: family}); g != exp {
			t.Fatalf("ApplyFamilyPrompts id=%q mismatch:\n got %q\nwant %q", id, g, exp)
		}
	})
}

// oracleCombine mirrors combine() in optimize.ts.
func oracleCombine(text, rendered string, mode PromptMode) string {
	if mode == ModeOverride {
		return rendered
	}
	if mode == ModeAppend {
		return text + "\n\n" + rendered
	}
	nl := strings.Index(text, "\n")
	if nl == -1 {
		return text + "\n\n" + rendered
	}
	head := text[:nl]
	tail := strings.TrimLeft(text[nl+1:], "\n")
	if tail == "" {
		return head + "\n\n" + rendered
	}
	return head + "\n\n" + strings.TrimRight(rendered, " \t\r\n\f\v") + "\n\n" + tail
}

const secureBase = "Intro line\nSecurity\nYou are Secure Build\n- keep secrets out\n- validate input\n\nCommunication\n- Answer plainly"
const secureWant = "Security\nYou are Secure Build\n- keep secrets out\n- validate input"

// Feature: opencode-parity-gaps, Property 4: Prompt modes compose
//
// **Validates: Requirements 3.10, 3.12**
func TestPropertyPromptModesCompose(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Bases with and without newline, leading blank lines, empty tails.
		first := rapid.StringMatching(`[A-Za-z0-9 .]{0,12}`).Draw(t, "first")
		sep := rapid.SampledFrom([]string{"", "\n", "\n\n", "\n\n\n"}).Draw(t, "sep")
		rest := rapid.SampledFrom([]string{"", "tail", "tail\nmore\n", "  indented"}).Draw(t, "rest")
		base := first + sep + rest
		fam := rapid.StringMatching(`[A-Za-z0-9 .\n]{0,20}`).Draw(t, "family")
		fam += rapid.SampledFrom([]string{"", "\n", " \t\n\n"}).Draw(t, "famtail")

		if g := ApplyPrompt(base, fam, ModeOverride); g != fam {
			t.Fatalf("override: got %q want %q", g, fam)
		}
		if g := ApplyPrompt(base, fam, ModeAppend); g != base+"\n\n"+fam {
			t.Fatalf("append: got %q", g)
		}
		g := ApplyPrompt(base, fam, ModeAfterFirstLine)
		if want := oracleCombine(base, fam, ModeAfterFirstLine); g != want {
			t.Fatalf("after-first-line base=%q fam=%q: got %q want %q", base, fam, g, want)
		}
		head := base
		if i := strings.Index(base, "\n"); i >= 0 {
			head = base[:i]
		}
		if !strings.HasPrefix(g, head+"\n\n") {
			t.Fatalf("first line of base not first: base=%q got=%q", base, g)
		}
		if !strings.HasPrefix(g[len(head)+2:], strings.TrimRight(fam, " \t\r\n")) {
			t.Fatalf("family not second: base=%q fam=%q got=%q", base, fam, g)
		}

		// Override through the full layer keeps the secure section.
		m := ModelMatch{ID: randomCase(t, "trinity", "tcase")}
		if got := ApplyFamilyPrompts(secureBase, m); got != familyText("trinity")+"\n\n"+secureWant {
			t.Fatalf("override+secure: got %q", got)
		}
		if got := ApplyFamilyPrompts("no section here", m); got != familyText("trinity") {
			t.Fatalf("override without section: got %q", got)
		}
		// Append and after-first-line through the full layer.
		if got := ApplyFamilyPrompts(base, ModelMatch{ID: randomCase(t, "claude", "ccase")}); got != base+"\n\n"+familyText("anthropic") {
			t.Fatalf("append via layer: got %q", got)
		}
		if got := ApplyFamilyPrompts(base, ModelMatch{ID: randomCase(t, "muse-ember", "mcase")}); !strings.HasPrefix(got, head+"\n\n") {
			t.Fatalf("after-first-line via layer: got %q", got)
		}
	})
}

// Feature: opencode-parity-gaps, Property 5: Config prompt is unchanged
//
// **Validates: Requirements 3.11**
func TestPropertyConfigPromptUnchanged(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		prompt := rapid.StringMatching(`[A-Za-z0-9 \n.]{1,40}`).Draw(t, "prompt")
		a, err := Resolve(config.Config{Agents: map[string]config.Agent{Build: {Prompt: prompt}}}, Build)
		if err != nil {
			t.Fatal(err)
		}
		provider := rapid.SampledFrom([]string{"openai", "anthropic", "google", "vertex", "x", ""}).Draw(t, "provider")
		id := genModelID(t)
		name := rapid.SampledFrom([]string{"", "Kimi"}).Draw(t, "name")
		family := rapid.SampledFrom([]string{"", "kimi"}).Draw(t, "family")
		if got := promptForModel(a, provider, id, name, family); got != a.Prompt || got != prompt {
			t.Fatalf("config prompt changed for %s/%s: got %q want %q", provider, id, got, prompt)
		}
		if got := promptFor(a, provider, id); got != prompt {
			t.Fatalf("promptFor changed config prompt: %q", got)
		}
	})
}
