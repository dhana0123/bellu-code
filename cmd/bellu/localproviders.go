package main

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	providerlocal "github.com/dhana0123/bellu-code/internal/core/provider/local"
)

// envRemoteWorkspace marks a server that runs in a remote workspace. Local
// model servers are then not probed, because 127.0.0.1 would name the
// remote machine.
const envRemoteWorkspace = "BELLU_REMOTE_WORKSPACE"

// remoteWorkspace reports whether envRemoteWorkspace is set to a true value.
func remoteWorkspace(getenv func(string) string) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(getenv(envRemoteWorkspace)))
	return err == nil && v
}

// registerLocalProviders adds ollama, lmstudio and vllm to reg. Their
// endpoints follow the live config, and every list they report is shown in
// the catalog.
func registerLocalProviders(reg *provider.Registry, current func() coreconfig.Config, creds *credential.Store,
	cat *catalog.Catalog, getenv func(string) string) (providerlocal.Set, error) {
	return providerlocal.Register(reg, providerlocal.Options{
		Endpoint: func(id string) string { return current().Providers[id].Endpoint },
		APIKey: func(id string) string {
			c, ok, err := creds.Get(id)
			if err != nil || !ok {
				return ""
			}
			return c.Key.Reveal()
		},
		Remote: remoteWorkspace(getenv),
		OnList: cat.SetLive,
	})
}
