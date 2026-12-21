package main

import (
	"context"

	apicve "github.com/dhana0123/bellu-code/internal/api/cve"
	"github.com/dhana0123/bellu-code/internal/bskgkey"
	"github.com/dhana0123/bellu-code/internal/core/credential"
)

// bskgKeyAPI adapts the key manager to the CVE API.
// onChange runs after a successful remove.
type bskgKeyAPI struct {
	m        *bskgkey.Manager
	onChange func()
}

func (a bskgKeyAPI) KeyState() apicve.KeyState {
	st := a.m.State()
	return apicve.KeyState{URL: st.URL, Configured: st.Configured, Last4: st.Last4, Persistent: st.Persistent}
}
func (a bskgKeyAPI) Remove(ctx context.Context) error { return a.changed(a.m.Remove(ctx)) }

func (a bskgKeyAPI) changed(err error) error {
	if err == nil && a.onChange != nil {
		a.onChange()
	}
	return err
}

// finishBSKGKey runs once the credential store is known. It loads a stored
// user-supplied key into the manager. No key is registered: the hosted source
// uses the Intel access token. refresh runs afterwards so the cache collector
// picks the key up. Safe on nil.
func (w *findingsWiring) finishBSKGKey(logger interface{ Println(...any) }, creds *credential.Store, refresh func()) {
	if w == nil || w.bskgKeys == nil || w.cve == nil {
		return
	}
	if creds != nil {
		if err := w.bskgKeys.AttachVault(context.Background(), credentialVault{creds}); err != nil {
			logger.Println("warning: bskg key store:", err)
		}
	}
	refresh()
}
