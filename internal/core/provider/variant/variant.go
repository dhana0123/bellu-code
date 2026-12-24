// Package variant ports variant.ts of OpenCode: it resolves the reasoning
// variants a model offers and selects one for an effort.
package variant

import (
	"fmt"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// Package specifiers the adapters pass to InfoFor as their default.
const (
	PkgAnthropic = "@opencode/ai/providers/anthropic"
	PkgBedrock   = "@opencode/ai/providers/amazon-bedrock"

	PkgOpenAI           = "@opencode/ai/providers/openai"            // responses
	PkgGoogle           = "@opencode/ai/providers/google"            // generate-content
	PkgOpenAICompatible = "@opencode/ai/providers/openai-compatible" // chat-completions
	PkgOpenRouter       = "@opencode/ai/providers/openrouter"        // chat-completions
)

// Variant is one selectable reasoning setting. Settings use the camelCase
// keys of variant.ts; Body holds raw request fields. Callers must not mutate
// the maps: variants are cached.
type Variant struct {
	ID       string         `json:"id"`
	Settings map[string]any `json:"settings,omitempty"`
	Body     map[string]any `json:"body,omitempty"`
}

type protocol func(m provider.ModelInfo, s provider.Support, all []provider.Support) []Variant

// packageSpec is the (provider, api) pair of a package specifier, as in
// provider-packages.generated.ts.
type packageSpec struct{ provider, api string }

// protocolFor ports protocolFor(): package override, then
// providerAPIProtocols[provider:api], then apiProtocols[api]. An unknown
// package has no protocol.
func protocolFor(pkg string) (protocol, bool) {
	if p, ok := packageOverrides[pkg]; ok {
		return p, p != nil
	}
	if to, ok := packageAliases[pkg]; ok {
		pkg = to
	}
	spec, ok := generatedPackageSpecs[pkg]
	if !ok {
		p, ok := aisdkProtocols[pkg]
		if !ok {
			p, ok = aisdkProtocols["aisdk:"+pkg]
		}
		return p, ok
	}
	if p, ok := providerAPIProtocols[spec.provider+":"+spec.api]; ok {
		return p, true
	}
	p, ok := apiProtocols[spec.api]
	return p, ok
}

// Resolve ports resolve(): the toggle "none" variant first, then the main
// list from effort, else budget, else toggle, deduplicated by id. nil
// supports means a single effort support (Requirement 4.17).
func Resolve(m provider.ModelInfo, supports []provider.Support) []Variant {
	if m.Package == "" {
		return nil
	}
	proto, ok := protocolFor(m.Package)
	if !ok {
		return nil
	}
	if supports == nil {
		supports = []provider.Support{{Type: provider.SupportEffort}}
	}
	var tog []Variant
	var effort, budget *provider.Support
	for i := range supports {
		switch s := &supports[i]; s.Type {
		case provider.SupportToggle:
			if tog == nil {
				tog = proto(m, provider.Support{Type: provider.SupportToggle}, supports)
			}
		case provider.SupportEffort:
			if effort == nil {
				effort = s
			}
		case provider.SupportBudget:
			if budget == nil {
				budget = s
			}
		}
	}
	var main []Variant
	switch {
	case effort != nil:
		main = proto(m, *effort, supports)
	case budget != nil:
		main = proto(m, *budget, supports)
	default:
		main = tog
	}
	var all []Variant
	for _, v := range tog {
		if v.ID == "none" {
			all = append(all, v)
		}
	}
	all = append(all, main...)
	seen := map[string]bool{}
	out := all[:0:0]
	for _, v := range all {
		if !seen[v.ID] {
			seen[v.ID] = true
			out = append(out, v)
		}
	}
	return out
}

// SupportsOf is the supports list to resolve with: nothing for a model
// without reasoning, the protocol default (one effort) when the catalog gave
// none, else m.Supports.
func SupportsOf(m provider.ModelInfo) []provider.Support {
	if !m.Reasoning {
		return []provider.Support{}
	}
	if m.Supports == nil {
		return []provider.Support{{Type: provider.SupportEffort}}
	}
	return m.Supports
}

var cache sync.Map // string -> []Variant

// variantsOf resolves m once per key.
func variantsOf(m provider.ModelInfo) []Variant {
	if !m.Reasoning {
		return nil
	}
	key := cacheKey(m)
	if v, ok := cache.Load(key); ok {
		return v.([]Variant)
	}
	v := Resolve(m, SupportsOf(m))
	cache.Store(key, v)
	return v
}

func cacheKey(m provider.ModelInfo) string {
	var b strings.Builder
	// nil Supports means the protocol default list, an empty one means no
	// options, so nil-ness is part of the key.
	fmt.Fprintf(&b, "%s|%s|%s|%d|%t|%t|%d", m.Package, m.ProviderID, m.ID, m.OutputLimit, m.Reasoning, m.Supports == nil, len(m.Supports))
	for _, s := range m.Supports {
		fmt.Fprintf(&b, ";%s,%v,%v", s.Type, s.HasValues, s.Values)
		for _, p := range []*int{s.Min, s.Max} {
			if p == nil {
				b.WriteString(",-")
			} else {
				fmt.Fprintf(&b, ",%d", *p)
			}
		}
	}
	return b.String()
}

// effortOf maps a variant id to the effort it stands for. persistent and
// unknown ids map to nothing.
func effortOf(id string) (provider.Effort, bool) {
	switch id {
	case "none":
		return provider.EffortOff, true
	case "thinking":
		return provider.EffortMedium, true
	case "persistent":
		return provider.EffortNone, false
	}
	e, ok := provider.ParseEffort(id)
	return e, ok
}

// Select picks the variant for an effort. EffortNone and models without
// reasoning select nothing. off and none select the "none" variant when the
// model has one. Any other effort selects the variant of that name, else the
// nearest active effort by rank, ties toward the lower one.
func Select(m provider.ModelInfo, e provider.Effort) (Variant, bool) {
	if e == provider.EffortNone {
		return Variant{}, false
	}
	list := variantsOf(m)
	if e.Rank() == 0 {
		for _, v := range list {
			if v.ID == "none" {
				return v, true
			}
		}
		return Variant{}, false
	}
	for _, v := range list {
		if v.ID == string(e) {
			return v, true
		}
	}
	best, bestDist, found := Variant{}, 0, false
	for _, v := range list {
		ve, ok := effortOf(v.ID)
		if !ok || ve.Rank() == 0 {
			continue
		}
		d := ve.Rank() - e.Rank()
		if d < 0 {
			d = -d
		}
		// list is in menu order, so strict < keeps the first of equals; ties
		// must go to the lower rank whatever the order.
		if !found || d < bestDist || (d == bestDist && ve.Rank() < mustRank(best.ID)) {
			best, bestDist, found = v, d, true
		}
	}
	return best, found
}

func mustRank(id string) int {
	e, _ := effortOf(id)
	return e.Rank()
}

// Efforts is the ordered effort list a model accepts: "none" is listed as
// off, "thinking" as medium, "persistent" is dropped.
func Efforts(m provider.ModelInfo) []provider.Effort {
	out := []provider.Effort{}
	seen := map[provider.Effort]bool{}
	for _, v := range variantsOf(m) {
		if e, ok := effortOf(v.ID); ok && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}

// DefaultEffort is medium when listed, else the lowest active effort, else
// EffortNone.
func DefaultEffort(list []provider.Effort) provider.Effort {
	best := provider.EffortNone
	for _, e := range list {
		if e == provider.EffortMedium {
			return e
		}
		if e.Rank() > 0 && (best == provider.EffortNone || e.Rank() < best.Rank()) {
			best = e
		}
	}
	return best
}

// InfoFor returns the request's model info, or one synthesized for a request
// built outside the agent loop: the adapter's package, protocol-default
// reasoning, and the request's model and output limit.
func InfoFor(req provider.Request, defaultPackage string) provider.ModelInfo {
	if req.Info != nil {
		return *req.Info
	}
	return provider.ModelInfo{
		Package:     defaultPackage,
		ID:          req.Model,
		OutputLimit: req.MaxOut,
		Reasoning:   true,
	}
}
