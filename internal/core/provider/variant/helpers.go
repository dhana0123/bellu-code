package variant

import "github.com/dhana0123/bellu-code/internal/core/provider"

// overlay is a Variant without its id: the settings and body a variant adds.
type overlay struct {
	settings map[string]any
	body     map[string]any
}

const (
	anthropicOutputTokenMax = 32_000
	// Alibaba thinking budget variants stay under 64k instead of reaching the
	// model's whole output limit. Used by the protocols of task 2.2.
	alibabaThinkingBudgetMax = 64_000
)

// defaultEfforts is EFFORTS of variant.ts.
func defaultEfforts() []string { return []string{"low", "medium", "high"} }

// adaptiveThinking returns a fresh ADAPTIVE_THINKING map.
func adaptiveThinking() map[string]any {
	return map[string]any{"type": "adaptive", "display": "summarized"}
}

func newVariant(id string, o overlay) Variant {
	return Variant{ID: id, Settings: o.settings, Body: o.body}
}

func efforts(values []string, spell func(effort string) overlay) []Variant {
	out := make([]Variant, 0, len(values))
	for _, e := range values {
		out = append(out, newVariant(e, spell(e)))
	}
	return out
}

func toggle(off, on overlay) []Variant {
	return []Variant{newVariant("none", off), newVariant("thinking", on)}
}

// thinking is the overlay {settings: {thinking: {type, ...extra}}}.
func thinking(typ string, extra map[string]any) overlay {
	return overlay{settings: map[string]any{"thinking": merge(map[string]any{"type": typ}, extra)}}
}

func thinkingBudget(tokens int) overlay {
	return thinking("enabled", map[string]any{"budgetTokens": tokens})
}

func thinkingBody(typ string) overlay {
	return overlay{body: map[string]any{"thinking": map[string]any{"type": typ}}}
}

// budgets ports budgets(): a "high" and a "max" variant fitted under the
// output limit and the ceiling. ceiling <= 0 means the model's output limit.
func budgets(m provider.ModelInfo, s provider.Support, spell func(tokens int) overlay, ceiling int) []Variant {
	if ceiling <= 0 {
		ceiling = m.OutputLimit
	}
	maximum := ceiling - 1
	if s.Max != nil {
		maximum = *s.Max
	}
	maximum = min(maximum, m.OutputLimit-1, ceiling-1)
	if maximum <= 0 {
		return nil
	}
	lo := 0
	if s.Min != nil {
		lo = *s.Min
	}
	high := min(max(lo, (maximum+1)/2), maximum)
	return []Variant{newVariant("high", spell(high)), newVariant("max", spell(maximum))}
}

// merge is the object spread {...a, ...b, ...}: later keys win. It always
// returns a new map.
func merge(maps ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// valuesOr is `support.values ?? def`.
func valuesOr(s provider.Support, def []string) []string {
	if s.HasValues {
		return s.Values
	}
	return def
}

func ptr[T any](v T) *T { return &v }
