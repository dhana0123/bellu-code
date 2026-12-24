package variant

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

type goldenSupport struct {
	Type   string    `json:"type"`
	Values *[]string `json:"values"`
	Min    *int      `json:"min"`
	Max    *int      `json:"max"`
}

type goldenModel struct {
	Name  string `json:"name"`
	Input struct {
		Package    string               `json:"package"`
		ProviderID string               `json:"providerID"`
		ModelID    string               `json:"modelID"`
		Limit      struct{ Output int } `json:"limit"`
		Supports   *[]goldenSupport     `json:"supports"`
	} `json:"input"`
	Variants []any `json:"variants"`
}

func (g goldenModel) info() (provider.ModelInfo, []provider.Support) {
	m := provider.ModelInfo{
		ProviderID:  g.Input.ProviderID,
		ID:          g.Input.ModelID,
		Package:     g.Input.Package,
		OutputLimit: g.Input.Limit.Output,
		Reasoning:   true,
	}
	var supports []provider.Support
	if g.Input.Supports != nil {
		supports = []provider.Support{}
		for _, s := range *g.Input.Supports {
			ps := provider.Support{Type: provider.SupportType(s.Type), Min: s.Min, Max: s.Max}
			if s.Values != nil {
				ps.HasValues, ps.Values = true, *s.Values
			}
			supports = append(supports, ps)
		}
	}
	return m, supports
}

// Feature: adaptive-model-layer, Property 14: Variant tables match OpenCode
// **Validates: Requirements 4.5, 4.6, 4.9, 4.11, 4.14, 4.15, 12.1, 12.2, 12.3**
func TestResolveMatchesOpenCode(t *testing.T) {
	raw, err := os.ReadFile("testdata/opencode_variants.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct{ Models []goldenModel }
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, g := range golden.Models {
		if _, ok := protocolFor(g.Input.Package); !ok {
			continue
		}
		checked++
		t.Run(g.Name, func(t *testing.T) {
			m, supports := g.info()
			b, err := json.Marshal(Resolve(m, supports))
			if err != nil {
				t.Fatal(err)
			}
			var got []any
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			if got == nil {
				got = []any{}
			}
			want := g.Variants
			if want == nil {
				want = []any{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got  %s\nwant %s", b, mustJSON(want))
			}
		})
	}
	if checked == 0 {
		t.Fatal("no Anthropic or Bedrock golden entries")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestUnknownPackageHasNoProtocol(t *testing.T) {
	m := provider.ModelInfo{Package: "@opencode/ai/providers/nope", ID: "x", OutputLimit: 1000}
	if got := Resolve(m, nil); got != nil {
		t.Fatalf("Resolve = %v, want nil", got)
	}
}

func claudeModel(id string, supports ...provider.Support) provider.ModelInfo {
	return provider.ModelInfo{Package: PkgAnthropic, ProviderID: "anthropic", ID: id, OutputLimit: 64000, Reasoning: true, Supports: supports}
}

func TestSelectClampsAndNone(t *testing.T) {
	// Claude 4.5 budget model: variants high, max.
	m := claudeModel("claude-sonnet-4-5", provider.Support{Type: provider.SupportBudget, Min: ptr(1024)})
	for e, want := range map[provider.Effort]string{
		provider.EffortLow: "high", provider.EffortMedium: "high", provider.EffortHigh: "high",
		provider.EffortXHigh: "high", // tie between high and max: lower wins
		provider.EffortMax:   "max",
	} {
		v, ok := Select(m, e)
		if !ok || v.ID != want {
			t.Errorf("Select(%s) = %q, %v, want %q", e, v.ID, ok, want)
		}
	}
	if _, ok := Select(m, provider.EffortOff); ok {
		t.Error("off selected a variant on a model without a none variant")
	}
	if _, ok := Select(m, provider.EffortNone); ok {
		t.Error("EffortNone selected a variant")
	}

	// Toggle model: none and thinking.
	tm := claudeModel("claude-sonnet-4-5", provider.Support{Type: provider.SupportToggle})
	for _, e := range []provider.Effort{provider.EffortOff, provider.EffortNoReasoning} {
		if v, ok := Select(tm, e); !ok || v.ID != "none" {
			t.Errorf("Select(%s) = %q, %v, want none", e, v.ID, ok)
		}
	}
	if v, ok := Select(tm, provider.EffortHigh); !ok || v.ID != "thinking" {
		t.Errorf("Select(high) on toggle = %q, %v", v.ID, ok)
	}
	if _, ok := Select(provider.ModelInfo{Package: PkgAnthropic, ID: "claude-sonnet-4-5"}, provider.EffortHigh); ok {
		t.Error("model without reasoning selected a variant")
	}
}

func TestEffortsAndDefault(t *testing.T) {
	tm := claudeModel("claude-sonnet-4-5", provider.Support{Type: provider.SupportToggle})
	got := Efforts(tm)
	want := []provider.Effort{provider.EffortOff, provider.EffortMedium}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("toggle Efforts = %v, want %v", got, want)
	}
	if e := DefaultEffort(got); e != provider.EffortMedium {
		t.Errorf("DefaultEffort = %q", e)
	}

	adaptive := claudeModel("claude-opus-4-6", provider.Support{Type: provider.SupportEffort, HasValues: true, Values: []string{"none", "low", "high", "max"}})
	got = Efforts(adaptive)
	want = []provider.Effort{provider.EffortOff, provider.EffortLow, provider.EffortHigh, provider.EffortMax}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Efforts = %v, want %v", got, want)
	}
	if e := DefaultEffort(got); e != provider.EffortLow {
		t.Errorf("DefaultEffort without medium = %q, want low", e)
	}
	if e := DefaultEffort(nil); e != provider.EffortNone {
		t.Errorf("DefaultEffort(nil) = %q", e)
	}
	if got := Efforts(provider.ModelInfo{Package: PkgAnthropic, ID: "x"}); len(got) != 0 || got == nil {
		t.Errorf("no-reasoning Efforts = %#v, want empty", got)
	}
}

func TestInfoFor(t *testing.T) {
	m := InfoFor(provider.Request{Model: "claude-x", MaxOut: 5}, PkgAnthropic)
	if m.Package != PkgAnthropic || m.ID != "claude-x" || m.OutputLimit != 5 || !m.Reasoning || m.Supports != nil {
		t.Fatalf("synthesized info = %+v", m)
	}
	info := provider.ModelInfo{ID: "a"}
	if got := InfoFor(provider.Request{Info: &info}, PkgBedrock); got.ID != "a" {
		t.Fatalf("InfoFor ignored req.Info: %+v", got)
	}
}

// A model with empty Supports (no options) and one with nil Supports (the
// protocol default list) must not share a cached variant list.
func TestCacheKeySeparatesNilAndEmptySupports(t *testing.T) {
	m := provider.ModelInfo{
		Package: PkgAnthropic, ProviderID: "anthropic", ID: "claude-sonnet-4-5-cachekey",
		OutputLimit: 64000, Reasoning: true, Supports: []provider.Support{},
	}
	empty := Efforts(m)
	m.Supports = nil
	def := Efforts(m)
	if len(def) == 0 {
		t.Fatalf("nil Supports resolved to no efforts (empty-Supports result %v leaked through the cache)", empty)
	}
	if reflect.DeepEqual(empty, def) {
		t.Fatalf("empty and nil Supports share efforts %v", def)
	}
	if got := Efforts(m); !reflect.DeepEqual(got, def) {
		t.Fatalf("nil Supports not stable: %v != %v", got, def)
	}
}
