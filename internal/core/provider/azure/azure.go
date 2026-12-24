// Package azure is the Azure OpenAI provider: the Responses API, or chat
// completions for models the catalog marks as chat, at the v1 API of one Azure
// OpenAI resource. The key is sent in
// the api-key header and the model id is the deployment name.
//
// Azure has no default address: the endpoint comes from
// providers.azure.endpoint, read on every request. Without it the provider
// is not configured, so it is not usable, and a request fails with a clear
// error.
package azure

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
)

// ID is the provider id of Azure OpenAI.
const ID = "azure"

// EnvKey is the environment variable that may hold the Azure OpenAI key.
const EnvKey = "AZURE_API_KEY"

// KeyHeader is the request header that carries the key.
const KeyHeader = "api-key"

// apiPath is the path of the v1 API under a resource address. The v1 API
// takes no api-version parameter.
const apiPath = "/openai/v1"

// Config configures the Azure provider.
type Config struct {
	// Endpoint returns providers.azure.endpoint, for example
	// https://<resource>.openai.azure.com/openai/v1. A bare resource address
	// gets the /openai/v1 path added.
	Endpoint    func() string
	APIKey      func() string
	Options     map[string]any
	IdleTimeout time.Duration
	Client      *http.Client
}

// Provider is the Azure OpenAI provider.
type Provider struct {
	cfg Config

	mu   sync.Mutex
	chat *openaicompat.Provider
	resp *openai.Provider
	base string
}

var (
	_ provider.Provider   = (*Provider)(nil)
	_ provider.Configured = (*Provider)(nil)
)

// New returns the Azure provider.
func New(cfg Config) *Provider { return &Provider{cfg: cfg} }

func (p *Provider) ID() string { return ID }

// NeedsCredentials is true: Azure OpenAI requires a key.
func (p *Provider) NeedsCredentials() bool { return true }

// Configured reports whether an endpoint is set.
func (p *Provider) Configured() bool { return p.BaseURL() != "" }

// BaseURL returns the v1 API base URL from the configured endpoint, or ""
// when none is set.
func (p *Provider) BaseURL() string {
	if p.cfg.Endpoint == nil {
		return ""
	}
	return normalize(p.cfg.Endpoint())
}

// normalize trims the endpoint and adds the v1 API path to a bare resource
// address (no path, or a path ending in /openai).
func normalize(raw string) string {
	e := strings.TrimRight(strings.TrimSpace(raw), "/")
	if e == "" {
		return ""
	}
	u, err := url.Parse(e)
	if err != nil {
		return e
	}
	switch strings.TrimRight(u.Path, "/") {
	case "":
		return e + apiPath
	case "/openai":
		return e + "/v1"
	}
	return e
}

// Stream sends req to the configured resource: to the Responses API unless
// the catalog says the model speaks chat completions (route.Select).
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	chat, resp := p.adapters()
	if chat == nil {
		return func(yield func(provider.Part, error) bool) {
			yield(nil, provider.NewError(ID, req.Model, 0, provider.KindInvalidRequest,
				"no Azure OpenAI endpoint: set providers.azure.endpoint to https://<resource>.openai.azure.com/openai/v1"))
		}
	}
	api, pkg := route.Select(ID, req.Model, req.Info)
	req = route.Retarget(req, pkg)
	if api == route.APIResponses {
		return resp.Stream(ctx, req)
	}
	return chat.Stream(ctx, req)
}

// adapters returns the chat and Responses adapters for the current endpoint,
// or nil when none is set.
func (p *Provider) adapters() (*openaicompat.Provider, *openai.Provider) {
	base := p.BaseURL()
	if base == "" {
		return nil, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.chat == nil || p.base != base {
		// Azure OpenAI caches prompt prefixes on its own and accepts
		// prompt_cache_key; it takes no cache marks.
		p.chat = openaicompat.New(openaicompat.Config{
			ID: ID, BaseURL: base, APIKey: p.cfg.APIKey, KeyHeader: KeyHeader, RequireKey: true,
			Options: p.cfg.Options, IdleTimeout: p.cfg.IdleTimeout, Client: p.cfg.Client,
			CacheKey: true, Headers: provider.MergeHeaders(ID, nil),
		})
		p.resp = openai.New(openai.Config{
			ID: ID, BaseURL: base, APIKey: p.cfg.APIKey, KeyHeader: KeyHeader,
			Package: route.Prefix + "azure/responses", Headers: provider.MergeHeaders(ID, nil),
			Options: p.cfg.Options, IdleTimeout: p.cfg.IdleTimeout, Client: p.cfg.Client,
		})
		p.base = base
	}
	return p.chat, p.resp
}
