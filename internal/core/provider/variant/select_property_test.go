package variant

import (
	"reflect"
	"sort"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"pgregory.net/rapid"
)

var selEffortPool = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

var selModelIDs = []string{
	"claude-3-7-sonnet-20250219", "claude-sonnet-4-5", "claude-opus-4-5", "claude-opus-4-6",
	"claude-sonnet-5", "gemini-2.5-pro", "gemini-3-pro-preview", "gpt-5", "gpt-5-codex",
	"deepseek-v3.1", "deepseek-reasoner", "kimi-k2-thinking", "glm-4.6", "qwen3-max", "other-model",
}

var selAllEfforts = []provider.Effort{
	provider.EffortNone, provider.EffortOff, provider.EffortNoReasoning, provider.EffortMinimal,
	provider.EffortLow, provider.EffortMedium, provider.EffortHigh, provider.EffortXHigh, provider.EffortMax,
}

func selPackages() []string {
	pkgs := make([]string, 0, len(generatedPackageSpecs)+4)
	for k := range generatedPackageSpecs {
		pkgs = append(pkgs, k)
	}
	sort.Strings(pkgs)
	return append(pkgs, PkgAnthropic, PkgBedrock, "unknown/package", "")
}

func selGenSupport() *rapid.Generator[provider.Support] {
	return rapid.Custom(func(t *rapid.T) provider.Support {
		s := provider.Support{Type: rapid.SampledFrom([]provider.SupportType{
			provider.SupportEffort, provider.SupportToggle, provider.SupportBudget,
		}).Draw(t, "type")}
		switch s.Type {
		case provider.SupportEffort:
			if rapid.Bool().Draw(t, "hasValues") {
				s.HasValues = true
				s.Values = rapid.SliceOfNDistinct(rapid.SampledFrom(selEffortPool), 0, 7,
					func(v string) string { return v }).Draw(t, "values")
			}
		case provider.SupportBudget:
			if rapid.Bool().Draw(t, "hasMin") {
				v := rapid.IntRange(0, 40_000).Draw(t, "min")
				s.Min = &v
			}
			if rapid.Bool().Draw(t, "hasMax") {
				v := rapid.IntRange(1, 64_000).Draw(t, "max")
				s.Max = &v
			}
		}
		return s
	})
}

func selGenModel() *rapid.Generator[provider.ModelInfo] {
	return rapid.Custom(func(t *rapid.T) provider.ModelInfo {
		m := provider.ModelInfo{
			ProviderID:  "prov",
			Package:     rapid.SampledFrom(selPackages()).Draw(t, "package"),
			ID:          rapid.SampledFrom(selModelIDs).Draw(t, "id"),
			OutputLimit: rapid.IntRange(0, 200_000).Draw(t, "out"),
			Reasoning:   rapid.Bool().Draw(t, "reasoning"),
		}
		if rapid.Bool().Draw(t, "hasSupports") {
			m.Supports = rapid.SliceOfN(selGenSupport(), 0, 4).Draw(t, "supports")
			if m.Supports == nil {
				m.Supports = []provider.Support{}
			}
		}
		return m
	})
}

// selList is the model's variant list as Select sees it.
func selList(m provider.ModelInfo) []Variant {
	if !m.Reasoning {
		return nil
	}
	return Resolve(m, SupportsOf(m))
}

// Feature: adaptive-model-layer, Property 7: Selection stays within the model's effort list
// **Validates: Requirements 4.18, 5.7, 5.8**
func TestProperty7SelectionStaysWithinEffortList(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := selGenModel().Draw(t, "model")
		e := rapid.SampledFrom(selAllEfforts).Draw(t, "effort")
		list := selList(m)
		got, ok := Select(m, e)

		if ok {
			found := false
			for _, v := range list {
				if v.ID == got.ID {
					found = true
				}
			}
			if !found {
				t.Fatalf("selected %q not in list %v", got.ID, list)
			}
		}
		if !m.Reasoning || e == provider.EffortNone {
			if ok {
				t.Fatalf("expected no variant for reasoning=%v effort=%q, got %q", m.Reasoning, e, got.ID)
			}
			return
		}
		if e.Rank() == 0 {
			has := false
			for _, v := range list {
				if v.ID == "none" {
					has = true
				}
			}
			if ok != has || (ok && got.ID != "none") {
				t.Fatalf("effort %q: has none=%v, got (%q, %v)", e, has, got.ID, ok)
			}
			return
		}
		for _, v := range list {
			if v.ID == string(e) {
				if !ok || got.ID != v.ID {
					t.Fatalf("listed effort %q: got (%q, %v)", e, got.ID, ok)
				}
				return
			}
		}
		// Not listed: nearest active listed effort, ties to the lower rank.
		var want *Variant
		bestD, bestR := 0, 0
		for i, v := range list {
			ve, vok := effortOf(v.ID)
			if !vok || ve.Rank() <= 0 {
				continue
			}
			d := ve.Rank() - e.Rank()
			if d < 0 {
				d = -d
			}
			if want == nil || d < bestD || (d == bestD && ve.Rank() < bestR) {
				want, bestD, bestR = &list[i], d, ve.Rank()
			}
		}
		if want == nil {
			if ok {
				t.Fatalf("effort %q: no active listed effort but selected %q", e, got.ID)
			}
			return
		}
		if !ok {
			t.Fatalf("effort %q: expected nearest %q, got none (list %v)", e, want.ID, list)
		}
		gr, _ := effortOf(got.ID)
		if gr.Rank() != bestR {
			t.Fatalf("effort %q: expected rank %d (%q), got %q rank %d", e, bestR, want.ID, got.ID, gr.Rank())
		}
	})
}

// Feature: adaptive-model-layer, Property 8: Effort list derives from options and protocol defaults
// **Validates: Requirements 4.17, 5.3**
func TestProperty8EffortListDerivesFromResolve(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := selGenModel().Draw(t, "model")
		got := Efforts(m)
		if got == nil {
			t.Fatalf("Efforts returned nil, want a non-nil list")
		}
		want := []provider.Effort{}
		seen := map[provider.Effort]bool{}
		for _, v := range selList(m) {
			var e provider.Effort
			switch v.ID {
			case "none":
				e = provider.EffortOff
			case "thinking":
				e = provider.EffortMedium
			case "persistent":
				continue
			default:
				pe, ok := provider.ParseEffort(v.ID)
				if !ok {
					continue
				}
				e = pe
			}
			if !seen[e] {
				seen[e] = true
				want = append(want, e)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Efforts = %v, want %v", got, want)
		}

		if m.Reasoning && m.Supports == nil {
			def := Resolve(m, []provider.Support{{Type: provider.SupportEffort}})
			ids := func(vs []Variant) []string {
				out := []string{}
				for _, v := range vs {
					out = append(out, v.ID)
				}
				return out
			}
			if !reflect.DeepEqual(ids(def), ids(selList(m))) {
				t.Fatalf("nil supports list %v != protocol default %v", ids(selList(m)), ids(def))
			}
		}
		if !m.Reasoning && len(got) != 0 {
			t.Fatalf("non-reasoning model has efforts %v", got)
		}
	})
}
