package catalog

import (
	"encoding/json"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// Feature: bellu-code-clean-rebuild, Property 26: Catalog merge
//
// **Validates: Requirements 7.8**

// Small id alphabets make base and override ids collide often.
func idGen() *rapid.Generator[string] {
	return rapid.SampledFrom([]string{"a", "b", "c", "d"})
}

func modalities() *rapid.Generator[[]string] {
	return rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"text", "image", "audio", "pdf"}), 1, 3, func(s string) string { return s })
}

func genModel(t *rapid.T) Model {
	in := modalities().Draw(t, "in")
	return Model{
		Name:  rapid.StringMatching(`[A-Za-z][A-Za-z0-9 ]{0,10}`).Draw(t, "name"),
		Limit: Limit{Context: rapid.IntRange(1, 1_000_000).Draw(t, "ctx"), Input: rapid.IntRange(0, 500_000).Draw(t, "lin"), Output: rapid.IntRange(1, 100_000).Draw(t, "lout")},
		Cost: Cost{
			Input: rapid.Float64Range(0, 100).Draw(t, "cin"), Output: rapid.Float64Range(0, 100).Draw(t, "cout"),
			CacheRead: rapid.Float64Range(0, 100).Draw(t, "ccr"), CacheWrite: rapid.Float64Range(0, 100).Draw(t, "ccw"),
		},
		Capabilities: Capabilities{
			Tools: rapid.Bool().Draw(t, "tools"), Reasoning: rapid.Bool().Draw(t, "reasoning"),
			Temperature: rapid.Bool().Draw(t, "temp"), Input: in, Output: []string{"text"},
			Attachment: hasAttachmentInput(in),
		},
		Disabled: rapid.Bool().Draw(t, "disabled"),
	}
}

func genSnapshot() *rapid.Generator[Snapshot] {
	return rapid.Custom(func(t *rapid.T) Snapshot {
		snap := Snapshot{}
		for _, pid := range rapid.SliceOfNDistinct(idGen(), 0, 3, func(s string) string { return s }).Draw(t, "providers") {
			sp := SnapshotProvider{Name: "Provider " + pid, Models: map[string]Model{}}
			for _, mid := range rapid.SliceOfNDistinct(idGen(), 0, 3, func(s string) string { return s }).Draw(t, "models") {
				sp.Models[mid] = genModel(t)
			}
			snap[pid] = sp
		}
		return snap
	})
}

func optPtr[T any](g *rapid.Generator[T], t *rapid.T, label string) *T {
	if !rapid.Bool().Draw(t, label+"?") {
		return nil
	}
	v := g.Draw(t, label)
	return &v
}

func genOverride(t *rapid.T) config.ModelOverride {
	var o config.ModelOverride
	if rapid.Bool().Draw(t, "hasName") {
		o.Name = rapid.StringMatching(`[A-Za-z][A-Za-z0-9 ]{0,10}`).Draw(t, "oname")
	}
	o.Disabled = optPtr(rapid.Bool(), t, "odisabled")
	if rapid.Bool().Draw(t, "hasLimit") {
		o.Limit = &config.ModelLimit{
			Context: rapid.IntRange(0, 2_000_000).Draw(t, "octx"),
			Input:   rapid.IntRange(0, 500_000).Draw(t, "olin"),
			Output:  rapid.IntRange(0, 100_000).Draw(t, "olout"),
		}
	}
	if rapid.Bool().Draw(t, "hasCost") {
		f := rapid.Float64Range(0, 100)
		o.Cost = &config.ModelCost{
			Input: optPtr(f, t, "ocin"), Output: optPtr(f, t, "ocout"),
			CacheRead: optPtr(f, t, "occr"), CacheWrite: optPtr(f, t, "occw"),
		}
	}
	if rapid.Bool().Draw(t, "hasCaps") {
		c := &config.ModelCapabilities{
			Tools:       optPtr(rapid.Bool(), t, "otools"),
			Reasoning:   optPtr(rapid.Bool(), t, "oreasoning"),
			Temperature: optPtr(rapid.Bool(), t, "otemp"),
		}
		if rapid.Bool().Draw(t, "hasIn") {
			c.Input = modalities().Draw(t, "oin")
		}
		if rapid.Bool().Draw(t, "hasOut") {
			c.Output = modalities().Draw(t, "oout")
		}
		o.Capabilities = c
	}
	return o
}

func genOverrides() *rapid.Generator[map[string]config.Provider] {
	return rapid.Custom(func(t *rapid.T) map[string]config.Provider {
		out := map[string]config.Provider{}
		for _, pid := range rapid.SliceOfNDistinct(idGen(), 0, 3, func(s string) string { return s }).Draw(t, "oproviders") {
			p := config.Provider{Models: map[string]config.ModelOverride{}}
			for _, mid := range rapid.SliceOfNDistinct(idGen(), 0, 3, func(s string) string { return s }).Draw(t, "omodels") {
				p.Models[mid] = genOverride(t)
			}
			out[pid] = p
		}
		return out
	})
}

func mustJSON(t *rapid.T, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestMergeProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		base := genSnapshot().Draw(t, "base")
		over := genOverrides().Draw(t, "overrides")
		before := mustJSON(t, base)
		beforeOver := mustJSON(t, over)

		got := Merge(base, over)

		// The snapshot and the config are never changed by the merge.
		if mustJSON(t, base) != before {
			t.Fatalf("base snapshot was modified")
		}
		if mustJSON(t, over) != beforeOver {
			t.Fatalf("overrides were modified")
		}

		// Every model of either source appears exactly once.
		want := map[string]bool{}
		for pid, p := range base {
			for mid := range p.Models {
				want[pid+"/"+mid] = true
			}
		}
		for pid, p := range over {
			for mid := range p.Models {
				want[pid+"/"+mid] = true
			}
		}
		have := map[string]Model{}
		for _, m := range got {
			k := m.ProviderID + "/" + m.ID
			if _, dup := have[k]; dup {
				t.Fatalf("model %s listed twice", k)
			}
			have[k] = m
		}
		if len(have) != len(want) {
			t.Fatalf("got %d models, want %d", len(have), len(want))
		}

		for k := range want {
			m, ok := have[k]
			if !ok {
				t.Fatalf("model %s missing from merge", k)
			}
			// Required fields are present.
			if m.ProviderID == "" || m.ID == "" || m.Name == "" {
				t.Fatalf("model %s lacks a required field: %+v", k, m)
			}
			if len(m.Capabilities.Input) == 0 && inBase(base, m) {
				t.Fatalf("model %s lost its input modalities", k)
			}

			bm, inB := baseModel(base, m)
			o, hasO := over[m.ProviderID].Models[m.ID]
			expect := bm
			if !inB {
				expect = Model{ProviderID: m.ProviderID, ID: m.ID, Name: m.ID}
			}
			if hasO {
				expect = expectedMerge(expect, o)
			}
			if mustJSON(t, m) != mustJSON(t, expect) {
				t.Fatalf("model %s:\n got  %s\n want %s", k, mustJSON(t, m), mustJSON(t, expect))
			}
		}

		// Output order is by provider id, then model id.
		if !slices.IsSortedFunc(got, func(a, b Model) int {
			if a.ProviderID != b.ProviderID {
				return compareStr(a.ProviderID, b.ProviderID)
			}
			return compareStr(a.ID, b.ID)
		}) {
			t.Fatalf("merge result is not sorted")
		}

		// Mutating the result cannot reach the snapshot.
		for i := range got {
			if len(got[i].Capabilities.Input) > 0 {
				got[i].Capabilities.Input[0] = "mutated"
			}
		}
		if mustJSON(t, base) != before {
			t.Fatalf("result shares memory with the base snapshot")
		}
	})
}

func compareStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func baseModel(base Snapshot, m Model) (Model, bool) {
	bm, ok := base[m.ProviderID].Models[m.ID]
	if ok {
		bm.ProviderID, bm.ID = m.ProviderID, m.ID
	}
	return bm, ok
}

func inBase(base Snapshot, m Model) bool {
	_, ok := base[m.ProviderID].Models[m.ID]
	return ok
}

// expectedMerge states the rule independently of the implementation: each
// field set in the override takes the override value, every other field keeps
// the base value.
func expectedMerge(m Model, o config.ModelOverride) Model {
	m.Capabilities.Input = slices.Clone(m.Capabilities.Input)
	m.Capabilities.Output = slices.Clone(m.Capabilities.Output)
	if o.Name != "" {
		m.Name = o.Name
	}
	if o.Disabled != nil {
		m.Disabled = *o.Disabled
	}
	if o.Limit != nil {
		if o.Limit.Context > 0 {
			m.Limit.Context = o.Limit.Context
		}
		if o.Limit.Input > 0 {
			m.Limit.Input = o.Limit.Input
		}
		if o.Limit.Output > 0 {
			m.Limit.Output = o.Limit.Output
		}
	}
	if c := o.Cost; c != nil {
		if c.Input != nil {
			m.Cost.Input = *c.Input
		}
		if c.Output != nil {
			m.Cost.Output = *c.Output
		}
		if c.CacheRead != nil {
			m.Cost.CacheRead = *c.CacheRead
		}
		if c.CacheWrite != nil {
			m.Cost.CacheWrite = *c.CacheWrite
		}
	}
	if c := o.Capabilities; c != nil {
		if c.Tools != nil {
			m.Capabilities.Tools = *c.Tools
		}
		if c.Reasoning != nil {
			m.Capabilities.Reasoning = *c.Reasoning
		}
		if c.Temperature != nil {
			m.Capabilities.Temperature = *c.Temperature
		}
		if c.Input != nil {
			m.Capabilities.Input = slices.Clone(c.Input)
			m.Capabilities.Attachment = slices.ContainsFunc(c.Input, func(s string) bool { return s != "text" })
		}
		if c.Output != nil {
			m.Capabilities.Output = slices.Clone(c.Output)
		}
	}
	return m
}
