// Package all registers every native provider adapter in a provider.Registry.
// It lives apart from package provider because each adapter imports provider.
package all

import (
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/anthropic"
	"github.com/dhana0123/bellu-code/internal/core/provider/bedrock"
	"github.com/dhana0123/bellu-code/internal/core/provider/copilot"
	"github.com/dhana0123/bellu-code/internal/core/provider/google"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
)

// NativeIDs lists the provider ids added by Register, sorted.
var NativeIDs = []string{
	bedrock.ID,
	anthropic.ID,
	copilot.ProviderID,
	google.ID,
	openai.ID,
}

// Options configures the adapters Register creates. Zero values use each
// adapter's defaults.
type Options struct {
	// Store holds credentials. It is required for github-copilot and used to
	// look up API keys for the other providers.
	Store *credential.Store
}

// Register adds anthropic, openai, google, amazon-bedrock and github-copilot
// to r. API keys are read from the credential store at request time.
func Register(r *provider.Registry, o Options) error {
	key := func(id string) func() string {
		return func() string {
			if o.Store == nil {
				return ""
			}
			c, ok, err := o.Store.Get(id)
			if err != nil || !ok {
				return ""
			}
			if c.Key != "" {
				return c.Key.Reveal()
			}
			return c.Access.Reveal()
		}
	}
	for _, p := range []provider.Provider{
		anthropic.New(anthropic.Config{APIKey: key(anthropic.ID)}),
		openai.New(openai.Config{APIKey: key(openai.ID)}),
		google.New(google.Config{APIKey: key(google.ID)}),
		bedrock.New(bedrock.Config{}),
		copilot.New(copilot.Config{Store: o.Store}),
	} {
		if err := r.Register(p); err != nil {
			return err
		}
	}
	return nil
}
