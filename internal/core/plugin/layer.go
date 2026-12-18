package plugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// AllowedConfigKeys are the top-level config keys a plugin may set.
// Permissions, paths, plugins, the server and the Bellu endpoints are left
// out, so a plugin cannot widen what the agent may do or where it may reach.
var AllowedConfigKeys = []string{"agents", "providers", "mcp", "skills", "commands", "websearch", "model", "small_model", "default_agent"}

// providerKeys a plugin may set on a provider it does not serve: names and
// model entries. Endpoint, headers, env and options of other providers stay
// the user's, so a plugin cannot send their requests, or keys, elsewhere.
var providerKeys = []string{"name", "models"}

var providerID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// buildLayer checks the config a plugin returned and adds the entries of
// the providers it serves. own lists those provider ids.
func buildLayer(plugin string, raw json.RawMessage, providers []ProviderSpec) (config.Config, error) {
	var top map[string]json.RawMessage
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &top); err != nil {
			return config.Config{}, fmt.Errorf("config: not a JSON object: %v", err)
		}
	}
	for k := range top {
		if !slices.Contains(AllowedConfigKeys, k) {
			return config.Config{}, fmt.Errorf("config: a plugin may not set %q (allowed: %s)", k, strings.Join(AllowedConfigKeys, ", "))
		}
	}
	own := map[string]bool{}
	for _, p := range providers {
		own[p.ID] = true
	}
	if b, ok := top["agents"]; ok {
		var agents map[string]map[string]json.RawMessage
		if err := json.Unmarshal(b, &agents); err != nil {
			return config.Config{}, fmt.Errorf("config: agents: %v", err)
		}
		for name, a := range agents {
			if _, ok := a["permissions"]; ok {
				return config.Config{}, fmt.Errorf("config: agents.%s.permissions: a plugin may not set permissions", name)
			}
		}
	}
	if b, ok := top["providers"]; ok {
		var provs map[string]map[string]json.RawMessage
		if err := json.Unmarshal(b, &provs); err != nil {
			return config.Config{}, fmt.Errorf("config: providers: %v", err)
		}
		for id, p := range provs {
			if own[id] {
				continue
			}
			for k := range p {
				if !slices.Contains(providerKeys, k) {
					return config.Config{}, fmt.Errorf("config: providers.%s.%s: a plugin may only set the name and models of a provider it does not serve", id, k)
				}
			}
		}
	}
	var layer config.Layer
	if len(top) > 0 {
		var err error
		if layer, err = config.Parse("plugin:"+plugin, raw); err != nil {
			return config.Config{}, fmt.Errorf("config: %v", err)
		}
	}
	cfg := layer.Config
	for _, p := range providers {
		if cfg.Providers == nil {
			cfg.Providers = map[string]config.Provider{}
		}
		entry := cfg.Providers[p.ID]
		if entry.Name == "" {
			entry.Name = p.Name
		}
		if entry.Models == nil {
			entry.Models = map[string]config.ModelOverride{}
		}
		for _, m := range p.Models {
			mo := entry.Models[m.ID]
			if mo.Name == "" {
				mo.Name = m.Name
			}
			if mo.Limit == nil && (m.Context > 0 || m.Output > 0) {
				mo.Limit = &config.ModelLimit{Context: m.Context, Output: m.Output}
			}
			entry.Models[m.ID] = mo
		}
		cfg.Providers[p.ID] = entry
	}
	return cfg, nil
}

func checkProviders(specs []ProviderSpec) error {
	seen := map[string]bool{}
	for _, p := range specs {
		if !providerID.MatchString(p.ID) {
			return fmt.Errorf("initialize: provider id %q must be lower-case letters, digits, - and _", p.ID)
		}
		if seen[p.ID] {
			return fmt.Errorf("initialize: provider %q is listed twice", p.ID)
		}
		seen[p.ID] = true
		if len(p.Models) == 0 {
			return fmt.Errorf("initialize: provider %q has no models", p.ID)
		}
		for _, m := range p.Models {
			if m.ID == "" {
				return fmt.Errorf("initialize: a model of provider %q has no id", p.ID)
			}
		}
	}
	return nil
}

// Layers returns the config layers of the running plugins, in name order.
func (m *Manager) Layers() []config.Layer {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := make([]string, 0, len(m.procs))
	for n, p := range m.procs {
		if p.layer != nil {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	out := make([]config.Layer, 0, len(names))
	for _, n := range names {
		out = append(out, config.Layer{Source: "plugin:" + n, Config: *m.procs[n].layer})
	}
	return out
}
