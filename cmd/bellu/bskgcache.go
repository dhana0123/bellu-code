package main

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	apicve "github.com/dhana0123/bellu-code/internal/api/cve"
	"github.com/dhana0123/bellu-code/internal/bskgcache"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/graph"
)

// bskgCredentialID is the credential store entry that holds bskg.api_key when
// the key routes write it.
const bskgCredentialID = "bskg"

// credentialVault stores the BSKG key in the credential store, which counts as
// the Bellu_Config layer for bskg.api_key.
type credentialVault struct{ creds *credential.Store }

func (v credentialVault) Get(context.Context) (string, bool) {
	c, ok, err := v.creds.Get(bskgCredentialID)
	if err != nil || !ok {
		return "", false
	}
	k := strings.TrimSpace(c.Key.Reveal())
	return k, k != ""
}
func (v credentialVault) Put(_ context.Context, key string) error {
	return v.creds.Set(bskgCredentialID, credential.Credential{Type: credential.TypeKey, Key: credential.Secret(key)})
}
func (v credentialVault) Delete(context.Context) error { return v.creds.Delete(bskgCredentialID) }

// bskgWiring runs the BSKG cache collector and keeps its settings current.
type bskgWiring struct {
	col *bskgcache.Collector
	cfg func() coreconfig.Config
	// hosted returns the hosted Graph address and key (the Intel access
	// token); both empty when not connected.
	hosted func() (url, key string)
	// onUnauth runs when the hosted Graph rejects the token.
	onUnauth func()
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// openBSKGCache starts the collector when the graph engine is ready. The
// collector does nothing without a key. Returns nil without a ready engine.
func openBSKGCache(logger *slog.Logger, eng graph.Engine, cfg func() coreconfig.Config, hosted func() (url, key string), onUnauth func()) *bskgWiring {
	if eng == nil || graph.StateOf(eng).Kind != graph.StateReady {
		return nil
	}
	w := &bskgWiring{cfg: cfg, hosted: hosted, onUnauth: onUnauth}
	w.col = bskgcache.New(bskgcache.Options{Engine: eng, Config: w.resolve(), Logger: logger})
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.wg.Add(1)
	go func() { defer w.wg.Done(); w.col.Run(ctx) }()
	return w
}

// resolve builds the collector settings: bskg.* from the Bellu_Config. An
// explicit bskg.api_key (own Graph) keeps its bskg.url. Otherwise the hosted
// target is used: <intel.url>/graph with the Intel access token. The retired
// hosted address in bskg.url is ignored.
func (w *bskgWiring) resolve() bskgcache.Config {
	b := w.cfg().BSKG
	if b == nil {
		b = &coreconfig.BSKG{}
	}
	out := bskgcache.Config{URL: b.URL, Key: bskgcache.Key(strings.TrimSpace(b.APIKey)),
		TTL: time.Duration(b.TTLHours) * time.Hour, BatchSize: b.BatchSize, RequestsPerMinute: b.RequestsPerMinute}
	if d, err := time.ParseDuration(b.BackoffInitial); err == nil {
		out.BackoffInitial = d
	}
	if d, err := time.ParseDuration(b.BackoffMax); err == nil {
		out.BackoffMax = d
	}
	if strings.TrimRight(out.URL, "/") == legacyHostedGraphURL {
		out.URL = ""
	}
	if out.Key == "" && w.hosted != nil {
		if url, key := w.hosted(); key != "" {
			out.URL, out.Key, out.OnUnauthorized = url, bskgcache.Key(strings.TrimSpace(key)), w.onUnauth
		}
	}
	if out.Key == "" {
		out.URL = ""
	}
	return out
}

// refresh applies the current settings and key. Safe on nil.
func (w *bskgWiring) refresh() {
	if w != nil {
		w.col.SetConfig(w.resolve())
	}
}

// stop ends the collector and waits for it. Safe on nil.
func (w *bskgWiring) stop() {
	if w != nil {
		w.cancel()
		w.wg.Wait()
	}
}

// cache returns the status source for the API, or nil (as a nil interface).
func (w *bskgWiring) cache() apicve.Cache {
	if w == nil {
		return nil
	}
	return bskgCacheAPI{w.col}
}

// bskgCacheAPI adapts the collector to the CVE API.
type bskgCacheAPI struct{ c *bskgcache.Collector }

func (a bskgCacheAPI) CacheStatus() apicve.CacheStatus {
	s := a.c.Status()
	return apicve.CacheStatus{Configured: s.Configured, LastSuccessAt: s.LastSuccessAt,
		Fresh: s.Fresh, Stale: s.Stale, Failed: s.Failed, LastError: s.LastError}
}
