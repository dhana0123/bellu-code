// Package xai is the xAI provider: the Responses API, or chat completions for
// models the catalog marks as chat, at the xAI API. It needs a key, stored or in EnvKey.
package xai

import (
	"context"
	"iter"
	"net/http"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
)

// ID is the provider id of xAI.
const ID = "xai"

// DefaultBaseURL is the xAI API base URL.
const DefaultBaseURL = "https://api.x.ai/v1"

// EnvKey is the environment variable that may hold the xAI key.
const EnvKey = "XAI_API_KEY"

// Config configures the xAI provider.
type Config struct {
	BaseURL     string // defaults to DefaultBaseURL (providers.xai.endpoint)
	APIKey      func() string
	Options     map[string]any
	IdleTimeout time.Duration
	Client      *http.Client
}

// Provider is the xAI provider. It calls the Responses API unless the catalog
// says the model speaks chat completions (route.Select).
type Provider struct {
	chat *openaicompat.Provider
	resp *openai.Provider
}

var _ provider.Provider = (*Provider)(nil)

// New returns the xAI provider. xAI caches prompt prefixes on its own and
// routes requests with the same prompt_cache_key to the same server, so the
// key is sent; it takes no cache marks.
func New(cfg Config) *Provider {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	return &Provider{
		chat: openaicompat.New(openaicompat.Config{
			ID:          ID,
			BaseURL:     base,
			APIKey:      cfg.APIKey,
			RequireKey:  true,
			Options:     cfg.Options,
			IdleTimeout: cfg.IdleTimeout,
			Client:      cfg.Client,
			CacheKey:    true,
		}),
		resp: openai.New(openai.Config{
			ID:          ID,
			BaseURL:     base,
			APIKey:      cfg.APIKey,
			Package:     route.Prefix + "xai",
			Options:     cfg.Options,
			IdleTimeout: cfg.IdleTimeout,
			Client:      cfg.Client,
		}),
	}
}

func (p *Provider) ID() string             { return ID }
func (p *Provider) NeedsCredentials() bool { return true }

// Stream sends req to the Responses or the chat completions endpoint.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	api, pkg := route.Select(ID, req.Model, req.Info)
	req = route.Retarget(req, pkg)
	if api == route.APIResponses {
		return p.resp.Stream(ctx, req)
	}
	return p.chat.Stream(ctx, req)
}
