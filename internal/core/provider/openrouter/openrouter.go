// Package openrouter is the OpenRouter provider: OpenAI-compatible chat
// completions at the OpenRouter base URL.
package openrouter

import (
	"net/http"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

// ID is the provider id of OpenRouter.
const ID = "openrouter"

// DefaultBaseURL is the OpenRouter API base URL.
const DefaultBaseURL = "https://openrouter.ai/api/v1"

// Config configures the OpenRouter provider.
type Config struct {
	BaseURL     string // defaults to DefaultBaseURL (providers.openrouter.endpoint)
	APIKey      func() string
	Headers     map[string]string // override the default attribution headers
	Options     map[string]any    // for example provider routing
	IdleTimeout time.Duration
	Client      *http.Client
}

// New returns the OpenRouter provider.
func New(cfg Config) *openaicompat.Provider {
	base := cfg.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	headers := map[string]string{"X-Title": "Bellu Code"}
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	return openaicompat.New(openaicompat.Config{
		ID:          ID,
		BaseURL:     base,
		APIKey:      cfg.APIKey,
		RequireKey:  true,
		Headers:     headers,
		Options:     cfg.Options,
		IdleTimeout: cfg.IdleTimeout,
		Client:      cfg.Client,
		CacheKey:    true,
		Gateway:     true,
	})
}
