package route

import (
	"context"
	"iter"
	"net/http"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/anthropic"
	"github.com/dhana0123/bellu-code/internal/core/provider/google"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

// Config wires the fallback to the catalog, credentials and live config.
type Config struct {
	// Lookup returns one model of a provider.
	Lookup func(providerID, modelID string) (catalog.Model, bool)
	// Models lists the models of a provider; nil or empty means the catalog
	// does not have the provider.
	Models func(providerID string) []catalog.Model
	// Key returns the credential reader of a provider.
	Key func(providerID string) func() string
	// Options returns providers.<id> from the live config.
	Options func(providerID string) config.Provider
	Client  *http.Client
}

// Factory returns the registry fallback. For provider id P it returns a
// *Provider that reports ID() == P and NeedsCredentials() == true, but only
// when the catalog has P.
func Factory(c Config) provider.Fallback {
	var mu sync.Mutex
	cache := map[string]*Provider{}
	return func(id string) (provider.Provider, bool) {
		if c.Models == nil || len(c.Models(id)) == 0 {
			return nil, false
		}
		mu.Lock()
		defer mu.Unlock()
		p, ok := cache[id]
		if !ok {
			p = &Provider{id: id, cfg: c, adapters: map[string]provider.Provider{}}
			cache[id] = p
		}
		return p, true
	}
}

// Provider dispatches each request to an adapter built for the model's route.
// Adapters are cached per (provider, package, base URL).
type Provider struct {
	id  string
	cfg Config

	mu       sync.Mutex
	adapters map[string]provider.Provider
}

func (p *Provider) ID() string             { return p.id }
func (p *Provider) NeedsCredentials() bool { return true }

// Configured reports whether at least one model of the provider routes.
func (p *Provider) Configured() bool {
	if p.cfg.Models == nil {
		return false
	}
	for _, m := range p.cfg.Models(p.id) {
		if p.Serves(m) {
			return true
		}
	}
	return false
}

// Serves reports whether a model of the provider has an adapter: its package
// routes, or the provider is a Custom_Provider with providers.<id>.endpoint.
func (p *Provider) Serves(m catalog.Model) bool {
	_, ok := p.route(m)
	return ok
}

// route resolves a model. A model whose package does not route is served by
// openaicompat at providers.<id>.endpoint when that is set (Custom_Provider).
func (p *Provider) route(m catalog.Model) (Route, bool) {
	if r, ok := Resolve(p.id, m); ok {
		// providers.<id>.endpoint beats the catalog API URL.
		if p.cfg.Options != nil {
			if ep := strings.TrimSpace(p.cfg.Options(p.id).Endpoint); ep != "" {
				r.BaseURL = ep
			}
		}
		return r, true
	}
	if p.cfg.Options != nil {
		if ep := p.cfg.Options(p.id).Endpoint; ep != "" {
			return Route{
				Package: "custom", API: APIChat, BaseURL: ep,
				Compat: Compat{ReasoningField: m.ReasoningField, MaxTokensField: m.MaxTokensField},
			}, true
		}
	}
	return Route{}, false
}

// Stream resolves the route of req.Model and streams through its adapter.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	fail := func(msg string) iter.Seq2[provider.Part, error] {
		return func(yield func(provider.Part, error) bool) {
			yield(nil, provider.NewError(p.id, req.Model, 0, provider.KindUnknownModel, msg))
		}
	}
	if p.cfg.Lookup == nil {
		return fail("provider package not supported")
	}
	m, ok := p.cfg.Lookup(p.id, req.Model)
	if !ok {
		return fail("model not found")
	}
	r, ok := p.route(m)
	if !ok {
		return fail("provider package not supported")
	}
	a, ok := p.adapter(r)
	if !ok {
		return fail("provider package not supported")
	}
	return a.Stream(ctx, req)
}

func (p *Provider) adapter(r Route) (provider.Provider, bool) {
	key := p.id + "\x00" + r.Package + "\x00" + r.BaseURL + "\x00" + string(r.API) + "\x00" + r.Compat.ReasoningField + "\x00" + r.Compat.MaxTokensField
	p.mu.Lock()
	defer p.mu.Unlock()
	if a, ok := p.adapters[key]; ok {
		return a, true
	}
	var apiKey func() string
	if p.cfg.Key != nil {
		apiKey = p.cfg.Key(p.id)
	}
	var opts config.Provider
	if p.cfg.Options != nil {
		opts = p.cfg.Options(p.id)
	}
	var a provider.Provider
	switch r.API {
	case APIChat, APIMistralChat:
		a = openaicompat.New(openaicompat.Config{
			ID: p.id, BaseURL: r.BaseURL, APIKey: apiKey, RequireKey: true,
			Headers: opts.Headers, Client: p.cfg.Client,
			Compat:  openaicompat.Compat{ReasoningField: r.Compat.ReasoningField, MaxTokensField: r.Compat.MaxTokensField},
			Mistral: r.API == APIMistralChat,
		})
	case APIMessages:
		ac := anthropic.Config{ID: p.id, BaseURL: r.BaseURL, Headers: opts.Headers, Client: p.cfg.Client}
		if spec, ok := Packages[r.Package]; ok && spec.Auth == AuthToken {
			ac.AuthToken = apiKey
		} else {
			ac.APIKey = apiKey
		}
		a = anthropic.New(ac)
	case APIResponses:
		a = openai.New(openai.Config{ID: p.id, BaseURL: r.BaseURL, APIKey: apiKey, Headers: opts.Headers, Client: p.cfg.Client})
	case APIGenerate:
		a = google.New(google.Config{ID: p.id, BaseURL: r.BaseURL, APIKey: apiKey, Headers: opts.Headers, Client: p.cfg.Client})
	default:
		return nil, false
	}
	p.adapters[key] = a
	return a, true
}
