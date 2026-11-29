package main

import (
	"context"
	"time"

	apicve "github.com/bellu/bellucode/services/bellud/internal/api/cve"
	"github.com/bellu/bellucode/services/bellud/internal/bskgkey"
	"github.com/bellu/bellucode/services/bellud/internal/config"
	"github.com/bellu/bellucode/services/bellud/internal/connectors"
)

// bskgVault stores the BSKG key in the connectors vault entry cve/bskg_api_key.
type bskgVault struct{ svc *connectors.Service }

func (v bskgVault) Get(ctx context.Context) (string, bool) {
	return v.svc.SecretGet(ctx, config.BSKGVaultEntry)
}
func (v bskgVault) Put(ctx context.Context, key string) error {
	return v.svc.SecretPut(ctx, config.BSKGVaultEntry, key)
}
func (v bskgVault) Delete(ctx context.Context) error {
	return v.svc.SecretDelete(ctx, config.BSKGVaultEntry)
}

// bskgKeyAPI adapts the key manager to the CVE API.
type bskgKeyAPI struct{ m *bskgkey.Manager }

func (a bskgKeyAPI) KeyState() apicve.KeyState {
	st := a.m.State()
	return apicve.KeyState{URL: st.URL, Configured: st.Configured, Last4: st.Last4, Persistent: st.Persistent}
}
func (a bskgKeyAPI) Register(ctx context.Context) error { return a.m.Register(ctx) }
func (a bskgKeyAPI) Remove(ctx context.Context) error   { return a.m.Remove(ctx) }

// finishBSKGKey runs once the connectors service is known. With a vault it
// loads the stored key (or stores one obtained earlier). Then, when Graph_Mode
// is on and no key exists, it registers one in the background so startup is
// not delayed by the network. Without a vault the key lives in memory for the
// run, which the settings tab shows. Safe on nil.
func (w *findingsWiring) finishBSKGKey(logger interface{ Println(...any) }, conn *connectorWiring) {
	if w == nil || w.bskgKeys == nil || w.cve == nil {
		return
	}
	if conn != nil && conn.svc != nil {
		if err := w.bskgKeys.AttachVault(context.Background(), bskgVault{conn.svc}); err != nil {
			logger.Println("warning: bskg key vault:", err)
		}
	}
	mgr, mode := w.bskgKeys, config.CVEMode(w.cve.Mode())
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := mgr.Ensure(ctx, mode); err != nil {
			logger.Println("warning: bskg key registration failed:", err)
		}
	}()
}
