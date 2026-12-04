// Package bskgkey manages the per-install BSKG API key: it registers one with
// BSKG, keeps it in the vault entry cve/bskg_api_key and applies it to the
// Graph_Mode client. The key never leaves this package except through the
// client it builds, and State carries only its last four characters.
package bskgkey

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/bellu/bellucode/services/bellud/internal/bskg"
	"github.com/bellu/bellucode/services/bellud/internal/config"
)

// ErrNotConfigured means cve.bskg_url is not set or is not usable.
var ErrNotConfigured = errors.New("cve.bskg_url is not set")

// Vault stores the key. The daemon backs it with the connectors vault.
type Vault interface {
	Get(ctx context.Context) (string, bool)
	Put(ctx context.Context, key string) error
	Delete(ctx context.Context) error
}

// State is the non-secret description of the key.
type State struct {
	URL        string
	Configured bool
	Last4      string // empty for keys shorter than 8 characters
	Persistent bool   // the key is in the vault, not only in memory
}

// Manager owns the key. The zero value is not usable; use New.
type Manager struct {
	mu         sync.Mutex
	cfg        config.CVE
	key        string
	vault      Vault
	persistent bool
	apply      func(*bskg.Client)
}

// New returns a Manager. cfg.BSKGKey may already hold a key from the
// environment. apply receives the client to use after every change.
func New(cfg config.CVE, apply func(*bskg.Client)) *Manager {
	return &Manager{cfg: cfg, key: cfg.BSKGKey.Reveal(), apply: apply}
}

// AttachVault connects the vault. A key already in the vault wins and is
// applied. Otherwise a key obtained before the vault was open is stored.
// An environment key is never copied into the vault.
func (m *Manager) AttachVault(ctx context.Context, v Vault) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vault = v
	if m.cfg.BSKGKey != "" {
		return nil
	}
	if k, ok := v.Get(ctx); ok {
		m.key, m.persistent = k, true
		m.applyLocked()
		return nil
	}
	if m.key != "" {
		if err := v.Put(ctx, m.key); err != nil {
			return err
		}
		m.persistent = true
	}
	return nil
}

// Key returns the current key, or "" when none is configured. It is for the
// bellu-scan child environment only and must never be logged.
func (m *Manager) Key() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.key
}

// State reports the connection state without revealing the key.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := State{URL: m.cfg.BSKGURL, Configured: m.key != "", Persistent: m.persistent}
	if len(m.key) >= 8 {
		st.Last4 = m.key[len(m.key)-4:]
	}
	return st
}

// Register asks BSKG for a new key and replaces the current one. On any
// failure the current key is kept. It returns a *bskg.GapError for BSKG
// failures and ErrNotConfigured when no usable URL is set.
func (m *Manager) Register(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(m.cfg.BSKGURL) == "" {
		return ErrNotConfigured
	}
	key, err := bskg.Register(ctx, m.cfg.BSKGURL, m.cfg.BSKGTimeout, nil)
	if err != nil {
		if bskg.Cause(err) == bskg.CauseNotConfigured {
			return ErrNotConfigured
		}
		return err
	}
	persistent := false
	if m.vault != nil {
		if perr := m.vault.Put(ctx, key); perr != nil {
			return perr
		}
		persistent = true
	}
	m.key, m.persistent = key, persistent
	m.applyLocked()
	return nil
}

// Remove forgets the key everywhere it is stored. An environment key can not
// be removed from here and stays in use.
func (m *Manager) Remove(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.vault != nil {
		if err := m.vault.Delete(ctx); err != nil {
			return err
		}
	}
	m.key, m.persistent = m.cfg.BSKGKey.Reveal(), false
	m.applyLocked()
	return nil
}

// Ensure registers a key when Graph_Mode is on, a URL is set and no key
// exists. It is a no-op otherwise.
func (m *Manager) Ensure(ctx context.Context, mode config.CVEMode) error {
	m.mu.Lock()
	skip := mode == config.CVEModeDB || m.cfg.BSKGURL == "" || m.key != ""
	m.mu.Unlock()
	if skip {
		return nil
	}
	return m.Register(ctx)
}

func (m *Manager) applyLocked() {
	if m.apply == nil {
		return
	}
	m.apply(bskg.New(bskg.Config{URL: m.cfg.BSKGURL, Key: m.key, Timeout: m.cfg.BSKGTimeout}))
}
