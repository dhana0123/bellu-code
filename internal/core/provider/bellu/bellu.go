// Package bellu is the Bellu-hosted provider: OpenAI-compatible chat
// completions at the configured inference endpoint.
package bellu

import (
	"net/http"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

// ID is the provider id of the Bellu-hosted provider.
const ID = "bellu"

// Config configures the Bellu-hosted provider.
type Config struct {
	Inference   string            // endpoints.inference; empty disables the provider
	APIKey      func() string     // Bellu API key lookup
	Headers     map[string]string // extra headers
	Options     map[string]any    // extra body fields
	IdleTimeout time.Duration
	Client      *http.Client
}

// New returns the provider, or false when no inference endpoint is set.
// The provider never sends a request to any other URL.
func New(cfg Config) (*openaicompat.Provider, bool) {
	base := strings.TrimSpace(cfg.Inference)
	if base == "" {
		return nil, false
	}
	return openaicompat.New(openaicompat.Config{
		ID:          ID,
		BaseURL:     base,
		APIKey:      cfg.APIKey,
		RequireKey:  true,
		Headers:     cfg.Headers,
		Options:     cfg.Options,
		IdleTimeout: cfg.IdleTimeout,
		Client:      cfg.Client,
	}), true
}
