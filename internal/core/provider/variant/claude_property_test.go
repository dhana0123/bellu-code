package variant

import (
	"fmt"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"pgregory.net/rapid"
)

// version is a Claude version drawn by the generators.
type claudeVersion struct{ major, minor int }

func (v claudeVersion) adaptive() bool { return v.major > 4 || (v.major == 4 && v.minor >= 6) }

func genAdaptiveVersion() *rapid.Generator[claudeVersion] {
	return rapid.Custom(func(t *rapid.T) claudeVersion {
		if rapid.Bool().Draw(t, "five") {
			return claudeVersion{5, rapid.IntRange(0, 9).Draw(t, "minor5")}
		}
		return claudeVersion{4, rapid.IntRange(6, 9).Draw(t, "minor4")}
	})
}

func genManualVersion() *rapid.Generator[claudeVersion] {
	return rapid.Custom(func(t *rapid.T) claudeVersion {
		if rapid.IntRange(0, 5).Draw(t, "pick") == 0 {
			return claudeVersion{3, 7}
		}
		return claudeVersion{4, rapid.IntRange(0, 5).Draw(t, "minor")}
	})
}

// genClaudeID builds an id in either order. A date suffix is only added in
// the family-first order: claudeInfo reads "sonnet-20250514" of a
// version-first id as version 20250514.
func genClaudeID(t *rapid.T, v claudeVersion, family string, bedrock bool) string {
	sep := rapid.SampledFrom([]string{"-", "."}).Draw(t, "sep")
	ver := fmt.Sprintf("%d%s%d", v.major, sep, v.minor)
	var id string
	if rapid.Bool().Draw(t, "familyFirst") {
		id = fmt.Sprintf("claude-%s-%s", family, ver)
		if rapid.Bool().Draw(t, "date") {
			id += fmt.Sprintf("-%04d%02d%02d", rapid.IntRange(2024, 2026).Draw(t, "y"), rapid.IntRange(1, 12).Draw(t, "mo"), rapid.IntRange(1, 28).Draw(t, "d"))
		}
	} else {
		id = fmt.Sprintf("claude-%s-%s", ver, family)
	}
	if bedrock {
		id = "anthropic." + id + "-v1:0"
	}
	return id
}

var claudeFamilies = []string{"opus", "sonnet", "haiku"}

func genFamily() *rapid.Generator[string] { return rapid.SampledFrom(claudeFamilies) }

func genEffortSupport() *rapid.Generator[provider.Support] {
	return rapid.Custom(func(t *rapid.T) provider.Support {
		s := provider.Support{Type: provider.SupportEffort}
		if rapid.Bool().Draw(t, "hasValues") {
			s.HasValues = true
			s.Values = rapid.SliceOfNDistinct(
				rapid.SampledFrom([]string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}),
				1, 7, func(v string) string { return v }).Draw(t, "values")
		}
		return s
	})
}

func genOutputLimit() *rapid.Generator[int] { return rapid.IntRange(0, 200_000) }

func claudeInfoOf(pkg, id string, out int, s provider.Support) provider.ModelInfo {
	return provider.ModelInfo{Package: pkg, ID: id, OutputLimit: out, Reasoning: true, Supports: []provider.Support{s}}
}

func thinkingOf(v Variant) map[string]any {
	th, _ := v.Settings["thinking"].(map[string]any)
	return th
}

// Feature: adaptive-model-layer, Property 10: Anthropic adaptive thinking for Claude 4.6 and later
// **Validates: Requirements 4.2**
func TestProperty10AnthropicAdaptiveThinking(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v := genAdaptiveVersion().Draw(t, "version")
		id := genClaudeID(t, v, genFamily().Draw(t, "family"), false)
		m := claudeInfoOf(PkgAnthropic, id, genOutputLimit().Draw(t, "out"), genEffortSupport().Draw(t, "support"))
		for _, got := range Resolve(m, m.Supports) {
			if got.ID == "none" {
				continue
			}
			th := thinkingOf(got)
			if th["type"] != "adaptive" || th["display"] != "summarized" {
				t.Fatalf("%s variant %q thinking = %v, want adaptive/summarized", id, got.ID, th)
			}
			if got.Settings["effort"] != got.ID {
				t.Fatalf("%s variant %q effort = %v, want %q", id, got.ID, got.Settings["effort"], got.ID)
			}
		}
	})
}

// Feature: adaptive-model-layer, Property 11: Manual Claude budgets stay under the ceiling
// **Validates: Requirements 4.3, 4.4**
func TestProperty11ManualBudgetsUnderCeiling(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v := genManualVersion().Draw(t, "version")
		family := genFamily().Draw(t, "family")
		if family == "opus" && v.major == 4 && v.minor == 5 {
			family = "sonnet" // Opus 4.5 has its own test below
		}
		id := genClaudeID(t, v, family, false)
		out := genOutputLimit().Draw(t, "out")
		s := provider.Support{Type: provider.SupportBudget}
		if rapid.Bool().Draw(t, "hasMin") {
			s.Min = ptr(rapid.IntRange(0, 40_000).Draw(t, "min"))
		}
		if rapid.Bool().Draw(t, "hasMax") {
			s.Max = ptr(rapid.IntRange(1, 64_000).Draw(t, "max"))
		}
		if rapid.Bool().Draw(t, "effortSupport") {
			s = provider.Support{Type: provider.SupportEffort} // manual models fall back to budgets
		}
		list := Resolve(claudeInfoOf(PkgAnthropic, id, out, s), []provider.Support{s})
		if s.Max == nil && (out >= 2) != (len(list) > 0) {
			t.Fatalf("%s out=%d: %d variants", id, out, len(list))
		}
		if len(list) == 0 {
			return
		}
		if len(list) != 2 || list[0].ID != "high" || list[1].ID != "max" {
			t.Fatalf("%s variants = %v, want [high max]", id, list)
		}
		var tokens [2]int
		for i, got := range list {
			n, ok := thinkingOf(got)["budgetTokens"].(int)
			if !ok {
				t.Fatalf("%s %q has no budgetTokens: %v", id, got.ID, got.Settings)
			}
			if n > 31_999 || n > out-1 {
				t.Fatalf("%s %q budgetTokens = %d, out = %d", id, got.ID, n, out)
			}
			tokens[i] = n
		}
		if tokens[0] > tokens[1] {
			t.Fatalf("%s high %d > max %d", id, tokens[0], tokens[1])
		}
	})
}

// Feature: adaptive-model-layer, Property 11: Manual Claude budgets stay under the ceiling (Opus 4.5)
// **Validates: Requirements 4.3, 4.4**
func TestProperty11Opus45Budget(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		id := genClaudeID(t, claudeVersion{4, 5}, "opus", false)
		out := genOutputLimit().Draw(t, "out")
		s := genEffortSupport().Draw(t, "support")
		list := Resolve(claudeInfoOf(PkgAnthropic, id, out, s), []provider.Support{s})
		want := min(16_000, out-1)
		if want < 1024 {
			if len(list) != 0 {
				t.Fatalf("%s out=%d: variants %v, want none", id, out, list)
			}
			return
		}
		for _, got := range list {
			if got.ID == "none" {
				continue
			}
			th := thinkingOf(got)
			if th["type"] != "enabled" || th["budgetTokens"] != want {
				t.Fatalf("%s out=%d %q thinking = %v, want budget %d", id, out, got.ID, th, want)
			}
		}
	})
}

func bedrockFields(t *rapid.T, v Variant) map[string]any {
	f, ok := v.Body["additionalModelRequestFields"].(map[string]any)
	if !ok {
		t.Fatalf("variant %q has no additionalModelRequestFields: %v", v.ID, v.Body)
	}
	return f
}

// Feature: adaptive-model-layer, Property 12: Bedrock Claude fields follow the model version
// **Validates: Requirements 4.7, 4.8**
func TestProperty12BedrockClaudeFields(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		adaptive := rapid.Bool().Draw(t, "adaptive")
		var v claudeVersion
		if adaptive {
			v = genAdaptiveVersion().Draw(t, "version")
		} else {
			v = genManualVersion().Draw(t, "version")
		}
		id := genClaudeID(t, v, genFamily().Draw(t, "family"), true)
		m := claudeInfoOf(PkgBedrock, id, genOutputLimit().Draw(t, "out"), genEffortSupport().Draw(t, "support"))
		for _, got := range Resolve(m, m.Supports) {
			f := bedrockFields(t, got)
			oc, _ := f["output_config"].(map[string]any)
			if oc["effort"] != got.ID {
				t.Fatalf("%s %q output_config = %v", id, got.ID, f["output_config"])
			}
			th, has := f["thinking"].(map[string]any)
			if adaptive {
				if !has || th["type"] != "adaptive" {
					t.Fatalf("%s %q thinking = %v, want adaptive", id, got.ID, f["thinking"])
				}
			} else if _, present := f["thinking"]; present {
				t.Fatalf("%s %q has thinking %v on a manual version", id, got.ID, f["thinking"])
			}
		}
	})
}
