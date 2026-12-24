package catalog

import (
	"encoding/json"
	"errors"
	"slices"
	"sort"
)

// The models.dev catalog (api.json) has no "providers" wrapper: each top-level
// key is a provider id, and a model states its capabilities as flat flags.
type devModel struct {
	Name        string `json:"name"`
	Family      string `json:"family"`
	Status      string `json:"status"`
	Attachment  bool   `json:"attachment"`
	Reasoning   bool   `json:"reasoning"`
	ToolCall    bool   `json:"tool_call"`
	Temperature bool   `json:"temperature"`
	ReleaseDate string `json:"release_date"`
	Modalities  struct {
		Input  []string `json:"input"`
		Output []string `json:"output"`
	} `json:"modalities"`
	Limit Limit   `json:"limit"`
	Cost  devCost `json:"cost"`

	ReasoningOptions []devReasonOpt  `json:"reasoning_options"`
	Interleaved      json.RawMessage `json:"interleaved"` // bool | string | {field}
	Provider         struct {
		NPM   string `json:"npm"`
		API   string `json:"api"`
		Shape string `json:"shape"`
	} `json:"provider"`
}

type devReasonOpt struct {
	Type   string    `json:"type"`
	Values []*string `json:"values"` // null entries allowed
	Min    *int      `json:"min"`
	Max    *int      `json:"max"`
}

type devProvider struct {
	Name   string                     `json:"name"`
	NPM    string                     `json:"npm"`
	API    string                     `json:"api"`
	Env    []string                   `json:"env"`
	Models map[string]json.RawMessage `json:"models"`
}

// parseModelsDev decodes the models.dev layout. Models that models.dev marks
// deprecated are left out, and so are models that are not for chat: those with
// no context or output limit, or whose output has no text (image and video
// generators). Like Parse, it skips what does not decode and fails
// when nothing usable is left.
func parseModelsDev(top map[string]json.RawMessage) (Snapshot, error) {
	snap := Snapshot{}
	n := 0
	for pid, raw := range top {
		var dp devProvider
		if pid == "" || json.Unmarshal(raw, &dp) != nil || len(dp.Models) == 0 {
			continue
		}
		p := SnapshotProvider{Name: dp.Name, NPM: dp.NPM, API: dp.API, Env: dp.Env, Models: map[string]Model{}}
		for mid, mraw := range dp.Models {
			var dm devModel
			if mid == "" || json.Unmarshal(mraw, &dm) != nil || dm.Status == "deprecated" || !chatModel(dm) {
				continue
			}
			wm := wireModel{
				Name: dm.Name, Limit: dm.Limit, Cost: dm.Cost.cost(), ReleaseDate: dm.ReleaseDate,
				Capabilities: Capabilities{
					Tools: dm.ToolCall, Reasoning: dm.Reasoning, Attachment: dm.Attachment, Temperature: dm.Temperature,
					Input: dm.Modalities.Input, Output: dm.Modalities.Output,
				},
				Family: dm.Family, Status: dm.Status, Route: effectiveRoute(dp, dm),
				Supports: reasoningSupports(dm), ReasoningField: interleavedField(dm.Interleaved),
			}
			m, ok := finishModel(pid, mid, wm)
			if !ok {
				continue
			}
			p.Models[mid] = m
			n++
		}
		if len(p.Models) > 0 {
			snap[pid] = p
		}
	}
	if n == 0 {
		return nil, errors.New("catalog has no usable models")
	}
	return snap, nil
}

// chatModel reports whether m can serve a chat turn.
func chatModel(m devModel) bool {
	if m.Limit.Context <= 0 || m.Limit.Output <= 0 {
		return false
	}
	return len(m.Modalities.Output) == 0 || slices.Contains(m.Modalities.Output, "text")
}

// reasoningSupports ports reasoning() of models.dev v1: a model that does not
// reason has none. Effort values drop null, "null" and "default".
func reasoningSupports(m devModel) []Support {
	if !m.Reasoning {
		return nil
	}
	var out []Support
	seen := map[string]bool{}
	for _, o := range m.ReasoningOptions {
		if seen[o.Type] {
			continue
		}
		switch o.Type {
		case "toggle":
			out = append(out, Support{Type: "toggle"})
		case "effort":
			s := Support{Type: "effort", HasValues: o.Values != nil}
			for _, v := range o.Values {
				if v != nil && *v != "null" && *v != "default" {
					s.Values = append(s.Values, *v)
				}
			}
			out = append(out, s)
		case "budget_tokens":
			out = append(out, Support{Type: "budget_tokens", Min: o.Min, Max: o.Max})
		default:
			continue
		}
		seen[o.Type] = true
	}
	return out
}

// interleavedField ports the `field` expression of convertModel: a string or
// {field} names the field, a boolean or absent value gives "".
func interleavedField(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Field string `json:"field"`
	}
	if json.Unmarshal(raw, &o) == nil {
		return o.Field
	}
	return ""
}

// effectiveRoute applies the model-level provider override over the
// provider value.
func effectiveRoute(p devProvider, m devModel) RouteFields {
	r := RouteFields{NPM: p.NPM, API: p.API, Shape: m.Provider.Shape}
	if m.Provider.NPM != "" {
		r.NPM = m.Provider.NPM
	}
	if m.Provider.API != "" {
		r.API = m.Provider.API
	}
	return r
}

// devCost is the models.dev cost object. Tiers carry {tier:{type,size}} and
// context_over_200k duplicates a 200k tier; explicit tiers win when present.
type devCost struct {
	Input      float64        `json:"input"`
	Output     float64        `json:"output"`
	CacheRead  float64        `json:"cache_read"`
	CacheWrite float64        `json:"cache_write"`
	Over200k   *devTierPrices `json:"context_over_200k"`
	Tiers      []struct {
		devTierPrices
		Tier struct {
			Type string  `json:"type"`
			Size float64 `json:"size"`
		} `json:"tier"`
	} `json:"tiers"`
}

type devTierPrices struct {
	Input      *float64 `json:"input"`
	Output     *float64 `json:"output"`
	CacheRead  *float64 `json:"cache_read"`
	CacheWrite *float64 `json:"cache_write"`
}

func (d devCost) cost() Cost {
	c := Cost{Input: d.Input, Output: d.Output, CacheRead: d.CacheRead, CacheWrite: d.CacheWrite}
	for _, t := range d.Tiers {
		if (t.Tier.Type == "" || t.Tier.Type == "context") && t.Tier.Size > 0 {
			c.Tiers = append(c.Tiers, CostTier{OverTokens: int(t.Tier.Size), Input: t.Input, Output: t.Output,
				CacheRead: t.CacheRead, CacheWrite: t.CacheWrite})
		}
	}
	if len(c.Tiers) == 0 && d.Over200k != nil {
		o := d.Over200k
		c.Tiers = []CostTier{{OverTokens: 200000, Input: o.Input, Output: o.Output, CacheRead: o.CacheRead, CacheWrite: o.CacheWrite}}
	}
	sort.Slice(c.Tiers, func(i, j int) bool { return c.Tiers[i].OverTokens < c.Tiers[j].OverTokens })
	return c
}
