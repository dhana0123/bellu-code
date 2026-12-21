package main

import (
	"context"
	"database/sql"
	"errors"

	ucfg "github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/setup"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// ownGraphKeys adapts the credential store to vulnsource.KeyStore.
type ownGraphKeys struct{ creds *credential.Store }

func (k ownGraphKeys) Get(context.Context) (ucfg.Secret, bool, error) {
	c, ok, err := k.creds.Get(vulnsource.OwnGraphKeyEntry)
	if err != nil || !ok {
		return "", false, err
	}
	v := c.Key.Reveal()
	return ucfg.Secret(v), v != "", nil
}

func (k ownGraphKeys) Put(_ context.Context, key ucfg.Secret) error {
	return k.creds.Set(vulnsource.OwnGraphKeyEntry, credential.Credential{Type: credential.TypeKey, Key: credential.Secret(key.Reveal())})
}

func (k ownGraphKeys) Delete(context.Context) error {
	return k.creds.Delete(vulnsource.OwnGraphKeyEntry)
}

// ownGraphURL adapts the config writer (the one behind PATCH /api/config) to
// vulnsource.URLStore. patch is bound once the core API exists.
type ownGraphURL struct {
	current func() config.Config
	patch   func(map[string]any) error
}

func (u ownGraphURL) Get(context.Context) (string, bool, error) {
	if v := u.current().Vuln; v != nil && v.GraphURL != "" {
		return v.GraphURL, true, nil
	}
	return "", false, nil
}

func (u ownGraphURL) write(v any) error {
	if u.patch == nil {
		return errors.New("config writer unavailable")
	}
	return u.patch(map[string]any{"vuln": map[string]any{"graph_url": v}})
}

func (u ownGraphURL) Set(_ context.Context, url string) error { return u.write(url) }
func (u ownGraphURL) Clear(context.Context) error             { return u.write(nil) }

// vulnSetup holds the setup and vulnerability-source services.
type vulnSetup struct {
	Resolver *vulnsource.Resolver
	OwnGraph *vulnsource.OwnGraph
	Cache    *vulnsource.Cache
	Setup    *setup.Service
	urls     *ownGraphURL
	// onOwnGraph runs after a successful Own_Graph save or remove.
	onOwnGraph func()
}

// newVulnSetup builds the services. The core API does not exist yet; call
// bind with its config writer once it does. intel may be nil (sign-in
// unavailable). Reuse Resolver for the scan plan (one Resolver per process).
func newVulnSetup(db *sql.DB, store *session.Store, creds *credential.Store,
	current func() config.Config, intel httpapi.IntelLogin, rd vulnResolverDeps, providers func(context.Context) (int, error)) *vulnSetup {
	urls := &ownGraphURL{current: current}
	keys := ownGraphKeys{creds}
	og := vulnsource.NewOwnGraph(keys, urls, nil)
	intelState := func(ctx context.Context) (string, string) {
		if intel == nil {
			return "signed_out", ""
		}
		st, err := intel.Status(ctx)
		if err != nil {
			return "signed_out", ""
		}
		if st.Connected {
			return "connected", st.Email
		}
		return st.State, st.Email
	}
	// One Resolver serves the setup status, vuln.source and the scan plan.
	res := newVulnResolver(rd)
	return &vulnSetup{
		Resolver: res, OwnGraph: og, Cache: vulnsource.NewCache(db), urls: urls,
		Setup: &setup.Service{
			Store:              store,
			ProvidersConnected: providers,
			ProjectCount: func(ctx context.Context) (int, error) {
				ps, err := store.ListProjects(ctx)
				return len(ps), err
			},
			Intel:              intelState,
			OwnGraphConfigured: func(ctx context.Context) bool { return og.State(ctx).Configured },
			Source:             res.Active,
			OnlineLookups: func() bool {
				v := current().Vuln
				return v == nil || v.OnlineLookups == nil || *v.OnlineLookups
			},
		},
	}
}

// bind sets the config writer of the Own_Graph URL store.
func (v *vulnSetup) bind(patch func(map[string]any) error) { v.urls.patch = patch }

// fill sets the vulnerability and setup dependencies of the core API.
func (v *vulnSetup) fill(d *httpapi.Deps) {
	d.Setup, d.VulnSource, d.OwnGraph, d.VulnGaps = v.Setup, v.Resolver, ownGraphNotify{v.OwnGraph, v}, v.Cache
	d.AssetID = belluscan.TargetID
}
