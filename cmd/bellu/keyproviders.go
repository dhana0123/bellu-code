package main

import (
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/azure"
	"github.com/dhana0123/bellu-code/internal/core/provider/xai"
)

// keyEnvNames are the built-in environment variables that may hold a
// provider key.
var keyEnvNames = map[string]string{
	xai.ID:   xai.EnvKey,
	azure.ID: azure.EnvKey,
}

// keyEnv returns the environment variables that may hold the key of a
// provider, in priority order: providers.<id>.env of the live config, the
// built-in name, then the catalog env list. catalogEnv may be nil. Names are
// de-duplicated, keeping the first position.
func keyEnv(current func() coreconfig.Config, catalogEnv func(id string) []string) func(id string) []string {
	return func(id string) []string {
		var names []string
		if p, ok := current().Providers[id]; ok {
			names = append(names, p.Env...)
		}
		if n, ok := keyEnvNames[id]; ok {
			names = append(names, n)
		}
		if catalogEnv != nil {
			names = append(names, catalogEnv(id)...)
		}
		seen := make(map[string]bool, len(names))
		out := names[:0]
		for _, n := range names {
			if n == "" || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
		return out
	}
}

// registerKeyProviders adds xai and azure to reg. The xAI endpoint is read
// once; the Azure endpoint follows the live config, and Azure is usable only
// while it is set.
func registerKeyProviders(reg *provider.Registry, current func() coreconfig.Config, key func(id string) func() string) error {
	cfg := current()
	xcfg := xai.Config{APIKey: key(xai.ID)}
	if p, ok := cfg.Providers[xai.ID]; ok {
		xcfg.BaseURL = p.Endpoint
	}
	if err := reg.Register(xai.New(xcfg)); err != nil {
		return err
	}
	return reg.Register(azure.New(azure.Config{
		Endpoint: func() string { return current().Providers[azure.ID].Endpoint },
		APIKey:   key(azure.ID),
	}))
}
