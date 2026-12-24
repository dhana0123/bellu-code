// Package modelpick resolves the model of a turn when the session and the
// agent name none (the Default_Model).
//
// Rule (behaviour observed in the old Bellu Code runtime, re-implemented):
//  1. the configured `model`, when its provider is usable and the catalog
//     does not mark it disabled;
//  2. else the newest released text model of every usable provider, ties
//     broken by provider id, then model id; when every candidate is a free
//     model of the hosted provider, PreferredFree goes first;
//  3. else ErrNoModel.
package modelpick

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Source says where a resolved model came from.
type Source string

const (
	SourceSession  Source = "session"  // the session's stored model
	SourceAgent    Source = "agent"    // the agent's configured model
	SourceConfig   Source = "config"   // config `model`
	SourceFallback Source = "fallback" // newest usable model
)

// Choice is a resolved model.
type Choice struct {
	ProviderID string
	ModelID    string
	Name       string
	Source     Source
}

// Ref returns "provider/model".
func (c Choice) Ref() string { return c.ProviderID + "/" + c.ModelID }

// ErrNoModel means no usable provider offers an enabled text model.
var ErrNoModel = errors.New("No model is available. Add a provider key in Settings, or set `model` in the config.")

// ErrUnavailable means the session names a model that cannot be used now.
type ErrUnavailable struct{ ProviderID, ModelID string }

func (e *ErrUnavailable) Error() string {
	return fmt.Sprintf("Model unavailable: %s/%s", e.ProviderID, e.ModelID)
}

// HostedID is the hosted provider whose free models PreferredFree orders.
const HostedID = "bellu"

// Inputs are read on every call, so config, credential and probe changes
// apply at once.
type Inputs struct {
	Config      func() config.Config
	Providers   *provider.Registry
	Credentials interface{ HasCredentials(id string) bool }
	// Active is the activation check of a provider that needs no key (a
	// local server that answers, the hosted provider). Nil counts every
	// keyless provider as active.
	Active func(id string) bool
	// Models returns the merged catalog for a config.
	Models func(config.Config) []catalog.Model
	// Routable reports whether a provider has an adapter for a model. Nil
	// counts every model as routable.
	Routable func(pid, mid string) bool
}

// Resolver resolves models. It is safe for concurrent use.
type Resolver struct{ in Inputs }

// New returns a Resolver over in.
func New(in Inputs) *Resolver { return &Resolver{in: in} }

func (r *Resolver) cfg() config.Config {
	if r.in.Config == nil {
		return config.Default()
	}
	return r.in.Config()
}

func (r *Resolver) models(cfg config.Config) []catalog.Model {
	if r.in.Models == nil {
		return nil
	}
	return r.in.Models(cfg)
}

// Usable reports whether provider id can serve a request now: it is
// registered, configured (provider.Configured), and it has a credential or
// (when it needs none) passes its activation check.
func (r *Resolver) Usable(id string) bool {
	if r.in.Providers == nil {
		return false
	}
	p, ok := r.in.Providers.Get(id)
	if !ok {
		return false
	}
	if c, ok := p.(provider.Configured); ok && !c.Configured() {
		return false
	}
	if r.in.Routable != nil {
		// A provider that lists models needs at least one routable one.
		listed, routable := false, false
		for _, m := range r.models(r.cfg()) {
			if m.ProviderID != id {
				continue
			}
			listed = true
			if r.in.Routable(id, m.ID) {
				routable = true
				break
			}
		}
		if listed && !routable {
			return false
		}
	}
	if p.NeedsCredentials() {
		return r.in.Credentials != nil && r.in.Credentials.HasCredentials(id)
	}
	return r.in.Active == nil || r.in.Active(id)
}

// lookup returns the catalog entry of a model, if any.
func lookup(models []catalog.Model, pid, mid string) (catalog.Model, bool) {
	for _, m := range models {
		if m.ProviderID == pid && m.ID == mid {
			return m, true
		}
	}
	return catalog.Model{}, false
}

// available reports whether pid/mid can be used: the provider is usable and
// the catalog does not disable the model. A model missing from the catalog
// is allowed, because configs may name models the bundled catalog lacks.
func (r *Resolver) available(models []catalog.Model, pid, mid string) (catalog.Model, bool) {
	if pid == "" || mid == "" || !r.Usable(pid) {
		return catalog.Model{}, false
	}
	m, found := lookup(models, pid, mid)
	if found && m.Disabled {
		return catalog.Model{}, false
	}
	if found && r.in.Routable != nil && !r.in.Routable(pid, mid) {
		return catalog.Model{}, false
	}
	if !found {
		m = catalog.Model{ProviderID: pid, ID: mid, Name: mid}
	}
	return m, true
}

// Default returns the Default_Model or ErrNoModel. It is deterministic for
// equal inputs.
func (r *Resolver) Default() (Choice, error) {
	cfg := r.cfg()
	models := r.models(cfg)
	if pid, mid, ok := SplitRef(cfg.Model); ok {
		if m, ok := r.available(models, pid, mid); ok {
			return Choice{ProviderID: pid, ModelID: mid, Name: m.Name, Source: SourceConfig}, nil
		}
	}
	var cands []catalog.Model
	usable := map[string]bool{}
	for _, m := range models {
		if m.Disabled || !textModel(m) {
			continue
		}
		if r.in.Routable != nil && !r.in.Routable(m.ProviderID, m.ID) {
			continue
		}
		u, seen := usable[m.ProviderID]
		if !seen {
			u = r.Usable(m.ProviderID)
			usable[m.ProviderID] = u
		}
		if u {
			cands = append(cands, m)
		}
	}
	if len(cands) == 0 {
		return Choice{}, ErrNoModel
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.ReleaseDate != b.ReleaseDate {
			return a.ReleaseDate > b.ReleaseDate // newest first; unknown dates last
		}
		if a.ProviderID != b.ProviderID {
			return a.ProviderID < b.ProviderID
		}
		return a.ID < b.ID
	})
	cands = preferFree(cands)
	m := cands[0]
	return Choice{ProviderID: m.ProviderID, ModelID: m.ID, Name: m.Name, Source: SourceFallback}, nil
}

// Turn resolves the model of one turn: the session model, then the agent
// model when it is available, then Default. It stores nothing. A session
// model that cannot be used is an *ErrUnavailable; it never falls back.
func (r *Resolver) Turn(sessionModel *session.ModelRef, agentModel string) (Choice, error) {
	cfg := r.cfg()
	models := r.models(cfg)
	if sessionModel != nil && sessionModel.ProviderID != "" && sessionModel.ModelID != "" {
		pid, mid := sessionModel.ProviderID, sessionModel.ModelID
		m, ok := r.available(models, pid, mid)
		if !ok {
			return Choice{}, &ErrUnavailable{ProviderID: pid, ModelID: mid}
		}
		return Choice{ProviderID: pid, ModelID: mid, Name: m.Name, Source: SourceSession}, nil
	}
	if pid, mid, ok := SplitRef(agentModel); ok {
		if m, ok := r.available(models, pid, mid); ok {
			return Choice{ProviderID: pid, ModelID: mid, Name: m.Name, Source: SourceAgent}, nil
		}
	}
	return r.Default()
}

// Limits returns the context and output limits of a model from the catalog;
// 0 means unknown.
func (r *Resolver) Limits(pid, mid string) (contextLimit, outputLimit int) {
	if m, ok := lookup(r.models(r.cfg()), pid, mid); ok {
		return m.Limit.Context, m.Limit.Output
	}
	return 0, 0
}

// AcceptsImages reports whether the catalog lists image input for a model.
// A model without an input list counts as accepting images when its
// attachment flag is set.
func (r *Resolver) AcceptsImages(pid, mid string) bool {
	m, ok := lookup(r.models(r.cfg()), pid, mid)
	if !ok {
		return false
	}
	if len(m.Capabilities.Input) == 0 {
		return m.Capabilities.Attachment
	}
	return slices.Contains(m.Capabilities.Input, "image")
}

// SupportsReasoning reports whether the catalog marks a model as reasoning
// capable. A model the catalog does not list is not.
func (r *Resolver) SupportsReasoning(pid, mid string) bool {
	m, ok := lookup(r.models(r.cfg()), pid, mid)
	return ok && m.Capabilities.Reasoning
}

// defaultPackages maps providers whose catalog entry may carry no npm to
// the package that selects their protocol.
var defaultPackages = map[string]string{
	"anthropic":      variant.PkgAnthropic,
	"openai":         variant.PkgOpenAI,
	"google":         variant.PkgGoogle,
	"amazon-bedrock": variant.PkgBedrock,
	"openrouter":     variant.PkgOpenRouter,
	"xai":            "@opencode/ai/providers/xai",
	"azure":          "@opencode/ai/providers/azure",
	"github-copilot": variant.PkgOpenAICompatible,
	"local":          variant.PkgOpenAICompatible,
	HostedID:         variant.PkgOpenAICompatible,
}

// packageOf returns the route package of a model: the routed package, else
// the provider's default, else "".
func packageOf(pid string, m catalog.Model) string {
	if m.Route.NPM != "" {
		if rt, ok := route.Resolve(pid, m); ok {
			return rt.Package
		}
	}
	return defaultPackages[pid]
}

func convertSupports(in []catalog.Support) []provider.Support {
	if len(in) == 0 {
		return nil
	}
	out := make([]provider.Support, len(in))
	for i, s := range in {
		out[i] = provider.Support{
			Type:      provider.SupportType(s.Type),
			Values:    slices.Clone(s.Values),
			HasValues: s.HasValues,
			Min:       s.Min,
			Max:       s.Max,
		}
	}
	return out
}

// Info describes a model for the provider adapters from the catalog; nil
// when the catalog does not list it. Supports is nil when the catalog gives
// none (the protocol default applies).
func (r *Resolver) Info(pid, mid string) *provider.ModelInfo {
	m, ok := lookup(r.models(r.cfg()), pid, mid)
	if !ok {
		return nil
	}
	return &provider.ModelInfo{
		ProviderID: pid, ID: mid, Family: m.Family,
		Package:      packageOf(pid, m),
		ContextLimit: m.Limit.Context, OutputLimit: m.Limit.Output,
		Reasoning:      m.Capabilities.Reasoning,
		Supports:       convertSupports(m.Supports),
		ReasoningField: m.ReasoningField, MaxTokensField: m.MaxTokensField,
	}
}

// Efforts is the ordered effort list of a model; empty for an unknown or
// non-reasoning model.
func (r *Resolver) Efforts(pid, mid string) []provider.Effort {
	info := r.Info(pid, mid)
	if info == nil || !info.Reasoning {
		return []provider.Effort{}
	}
	return variant.Efforts(*info)
}

// DefaultEffort is the effort a model starts with (see variant.DefaultEffort).
func (r *Resolver) DefaultEffort(pid, mid string) provider.Effort {
	return variant.DefaultEffort(r.Efforts(pid, mid))
}

// Prices returns the catalog prices of a model; false when the catalog does
// not list it.
func (r *Resolver) Prices(pid, mid string) (session.Prices, bool) {
	m, ok := lookup(r.models(r.cfg()), pid, mid)
	if !ok {
		return session.Prices{}, false
	}
	c := m.Cost
	pr := session.Prices{Input: c.Input, Output: c.Output, CacheRead: c.CacheRead, CacheWrite: c.CacheWrite}
	for _, t := range c.Tiers {
		pr.Tiers = append(pr.Tiers, session.PriceTier{OverTokens: int64(t.OverTokens), Input: t.Input, Output: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite})
	}
	return pr, true
}

// textModel reports whether a model reads and writes text (unknown counts
// as text).
func textModel(m catalog.Model) bool {
	has := func(list []string) bool {
		if len(list) == 0 {
			return true
		}
		for _, v := range list {
			if strings.HasPrefix(v, "text") {
				return true
			}
		}
		return false
	}
	return has(m.Capabilities.Input) && has(m.Capabilities.Output)
}

// preferFree moves PreferredFree to the front when every candidate is a
// free model of the hosted provider.
func preferFree(models []catalog.Model) []catalog.Model {
	if len(PreferredFree) == 0 {
		return models
	}
	for _, m := range models {
		if m.ProviderID != HostedID || m.Cost.Input > 0 {
			return models
		}
	}
	out := make([]catalog.Model, 0, len(models))
	picked := map[string]bool{}
	for _, id := range PreferredFree {
		for _, m := range models {
			if m.ID == id && !picked[id] {
				out = append(out, m)
				picked[id] = true
			}
		}
	}
	for _, m := range models {
		if !picked[m.ID] {
			out = append(out, m)
		}
	}
	return out
}

// SplitRef splits "provider/model#variant" into provider and model ids.
func SplitRef(ref string) (providerID, modelID string, ok bool) {
	if i := strings.IndexByte(ref, '#'); i >= 0 {
		ref = ref[:i]
	}
	i := strings.IndexByte(ref, '/')
	if i <= 0 || i == len(ref)-1 {
		return "", "", false
	}
	return ref[:i], ref[i+1:], true
}
