package main

import (
	"os"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/websearch"
)

// newWebSearch builds the search service of the websearch tool. Keys are
// read on every search: the credential stored under the backend id first,
// then its environment variable. Config websearch wins over the choice the
// user stored.
func newWebSearch(current func() coreconfig.Config, creds *credential.Store, settings websearch.SettingStore, asker websearch.Asker) *websearch.Service {
	key := func(id, env string) func() string {
		return func() string {
			if c, ok, err := creds.Get(id); err == nil && ok {
				if c.Key != "" {
					return c.Key.Reveal()
				}
			}
			return os.Getenv(env)
		}
	}
	return &websearch.Service{
		Backends: []websearch.Backend{
			&websearch.Exa{Key: key("exa", "EXA_API_KEY")},
			&websearch.Tavily{Key: key("tavily", "TAVILY_API_KEY")},
		},
		Settings:  settings,
		Questions: asker,
		Configured: func() websearch.Selection {
			return websearch.Selection(current().WebSearchChoice())
		},
	}
}
