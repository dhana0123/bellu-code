package variant

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"pgregory.net/rapid"
)

const pkgMistral = "@opencode/ai/providers/mistral"

var wireEffortPool = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// wireGenModel draws a reasoning model on pkg whose supports hold one effort
// support, with or without explicit values, and sometimes a budget support
// (ignored while an effort support exists).
func wireGenModel(t *rapid.T, pkg, providerID string) provider.ModelInfo {
	eff := provider.Support{Type: provider.SupportEffort}
	if rapid.Bool().Draw(t, "hasValues") {
		eff.HasValues = true
		eff.Values = rapid.SliceOfNDistinct(rapid.SampledFrom(wireEffortPool), 1, 7,
			func(v string) string { return v }).Draw(t, "values")
	}
	supports := []provider.Support{eff}
	if rapid.Bool().Draw(t, "withBudget") {
		max := rapid.IntRange(1, 64_000).Draw(t, "budgetMax")
		supports = append(supports, provider.Support{Type: provider.SupportBudget, Max: &max})
	}
	if rapid.Bool().Draw(t, "explicitSupports") {
		return provider.ModelInfo{
			ProviderID: providerID, Package: pkg, Reasoning: true, Supports: supports,
			ID:          rapid.StringMatching(`[a-z][a-z0-9.-]{0,15}`).Draw(t, "id"),
			OutputLimit: rapid.IntRange(0, 200_000).Draw(t, "out"),
		}
	}
	// Catalog gave no supports: the protocol default effort list.
	return provider.ModelInfo{
		ProviderID: providerID, Package: pkg, Reasoning: true,
		ID:          rapid.StringMatching(`[a-z][a-z0-9.-]{0,15}`).Draw(t, "id"),
		OutputLimit: rapid.IntRange(0, 200_000).Draw(t, "out"),
	}
}

func wireList(t *rapid.T, m provider.ModelInfo) []Variant {
	list := Resolve(m, SupportsOf(m))
	if len(list) == 0 && (m.Supports == nil || (m.Supports[0].HasValues && len(m.Supports[0].Values) > 0)) {
		t.Fatalf("empty variant list for %+v", m)
	}
	return list
}

// Feature: adaptive-model-layer, Property 13: Effort reaches the wire for effort-style protocols
// **Validates: Requirements 4.10, 4.12, 4.13, 4.16**
func TestProperty13EffortReachesWireGemini(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := wireGenModel(t, PkgGoogle, "google")
		for _, v := range wireList(t, m) {
			w := GoogleWire(v)
			tc, ok := w["thinkingConfig"].(map[string]any)
			if !ok {
				t.Fatalf("variant %q: no thinkingConfig in %v", v.ID, w)
			}
			if tc["includeThoughts"] != true {
				t.Fatalf("variant %q: includeThoughts = %v", v.ID, tc["includeThoughts"])
			}
			if tc["thinkingLevel"] != v.ID {
				t.Fatalf("variant %q: thinkingLevel = %v", v.ID, tc["thinkingLevel"])
			}
		}
	})
}

// Feature: adaptive-model-layer, Property 13: Effort reaches the wire for effort-style protocols
// **Validates: Requirements 4.10, 4.12, 4.13, 4.16**
func TestProperty13EffortReachesWireResponses(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := wireGenModel(t, PkgOpenAI, "openai")
		for _, v := range wireList(t, m) {
			w := ResponsesWire(v)
			r, ok := w["reasoning"].(map[string]any)
			if !ok {
				t.Fatalf("variant %q: no reasoning in %v", v.ID, w)
			}
			if r["effort"] != v.ID {
				t.Fatalf("variant %q: reasoning.effort = %v", v.ID, r["effort"])
			}
			if r["summary"] != "auto" {
				t.Fatalf("variant %q: reasoning.summary = %v", v.ID, r["summary"])
			}
			found := false
			switch inc := w["include"].(type) {
			case []string:
				for _, s := range inc {
					found = found || s == "reasoning.encrypted_content"
				}
			case []any:
				for _, s := range inc {
					found = found || s == "reasoning.encrypted_content"
				}
			}
			if !found {
				t.Fatalf("variant %q: include = %v", v.ID, w["include"])
			}
		}
	})
}

// Feature: adaptive-model-layer, Property 13: Effort reaches the wire for effort-style protocols
// **Validates: Requirements 4.10, 4.12, 4.13, 4.16**
func TestProperty13EffortReachesWireChat(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pkg := rapid.SampledFrom([]string{PkgOpenAICompatible, pkgMistral, PkgOpenAICompatible}).Draw(t, "pkg")
		providerID := rapid.StringMatching(`[a-z][a-z0-9-]{0,11}`).
			Filter(func(s string) bool { return s != "nvidia" }).Draw(t, "provider")
		m := wireGenModel(t, pkg, providerID)
		for _, v := range wireList(t, m) {
			w := ChatWire(v)
			if w["reasoning_effort"] != v.ID {
				t.Fatalf("pkg %s variant %q: reasoning_effort = %v", pkg, v.ID, w["reasoning_effort"])
			}
		}
	})
}
