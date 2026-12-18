// Package xai is the xAI provider: OpenAI-compatible chat completions at the
// xAI API. It needs a key, stored or in EnvKey.
package xai

import (
	"net/http"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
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

// New returns the xAI provider. xAI caches prompt prefixes on its own and
// routes requests with the same prompt_cache_key to the same server, so the
// key is sent; it takes no cache marks.
func New(cfg Config) *openaicompat.Provider {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	return openaicompat.New(openaicompat.Config{
		ID:          ID,
		BaseURL:     base,
		APIKey:      cfg.APIKey,
		RequireKey:  true,
		Options:     cfg.Options,
		IdleTimeout: cfg.IdleTimeout,
		Client:      cfg.Client,
		CacheKey:    true,
	})
}
