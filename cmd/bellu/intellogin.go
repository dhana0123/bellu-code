package main

import (
	"context"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/bskgkey"
	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/cvesource"
	"github.com/dhana0123/bellu-code/internal/intellogin"
)

// intelActor is the audit actor of the mode change made by the Intel login.
const intelActor = "intel-login"

// legacyHostedGraphURL is the address older builds used for the hosted Graph.
// It is compared against only, to clean up the key those builds stored; no
// code connects to it.
const legacyHostedGraphURL = "https://graph.belluai.com"

// intelVault keeps the Intel entries in the credential store, one credential
// per entry name (intel/refresh_token, intel/access_token, intel/account).
type intelVault struct{ creds *credential.Store }

func (v intelVault) Get(_ context.Context, entry string) (string, bool, error) {
	c, ok, err := v.creds.Get(entry)
	if err != nil || !ok {
		return "", false, err
	}
	val := c.Key.Reveal()
	return val, val != "", nil
}

func (v intelVault) Put(_ context.Context, entry, value string) error {
	return v.creds.Set(entry, credential.Credential{Type: credential.TypeKey, Key: credential.Secret(value)})
}

func (v intelVault) Delete(_ context.Context, entry string) error { return v.creds.Delete(entry) }

// intelBridge is the httpapi.IntelLogin handed to NewCore. The key manager,
// the cache refresh and the listener exist only after NewCore, so they are
// bound later; until then the sign-in answers as unavailable.
type intelBridge struct {
	svc      *intellogin.Service
	intelURL string // intel.url in effect

	mu      sync.Mutex
	base    string
	keys    *bskgkey.Manager
	refresh func()
	modes   modeSetter
}

// modeSetter reads and audits the CVE mode (the *cvesource.DB methods).
type modeSetter interface {
	Mode() cvesource.Mode
	SetModeAudited(ctx context.Context, v, actor string) (cvesource.Mode, error)
}

// newIntelBridge builds the service over the credential store. intelURL is
// intel.url; an empty value uses the default. No network call happens here.
func newIntelBridge(creds *credential.Store, intelURL string) (*intelBridge, error) {
	if strings.TrimSpace(intelURL) == "" {
		intelURL = coreconfig.DefaultIntelURL
	}
	if err := coreconfig.ValidateIntelURL(intelURL); err != nil {
		return nil, err
	}
	b := &intelBridge{intelURL: intelURL}
	svc, err := intellogin.NewService(intellogin.Options{
		IntelURL: intelURL, Vault: intelVault{creds},
		OnChange: b.onChange, ClearLegacyKey: b.clearLegacyKey, SwitchMode: b.switchMode,
	})
	if err != nil {
		return nil, err
	}
	b.svc = svc
	return b, nil
}

// bind attaches the late pieces. base is the redirect base from the bound
// listener, empty when it is not loopback.
func (b *intelBridge) bind(keys *bskgkey.Manager, refresh func(), modes modeSetter, base string) {
	b.mu.Lock()
	b.keys, b.refresh, b.modes, b.base = keys, refresh, modes, base
	b.mu.Unlock()
}

func (b *intelBridge) parts() (*bskgkey.Manager, func(), modeSetter) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.keys, b.refresh, b.modes
}

// onChange refreshes everything built from the Intel tokens: the scan plan
// reads the target per run, while the CVE detail client and the cache
// collector are rebuilt by the bound refresh function.
func (b *intelBridge) onChange(context.Context) {
	_, refresh, _ := b.parts()
	if refresh != nil {
		refresh()
	}
}

// hostedTarget returns the Graph address and bearer token of the hosted
// source: <intel.url>/graph and the Intel access token. Both are empty unless
// the account is connected. Safe on nil.
func (b *intelBridge) hostedTarget() (url, key string) {
	if b == nil || b.svc == nil {
		return "", ""
	}
	key = b.svc.AccessToken(context.Background())
	if key == "" {
		return "", ""
	}
	return strings.TrimRight(b.intelURL, "/") + "/graph", key
}

// hostedClient builds the hosted Graph client for the CVE detail views. A
// 401 from the gateway marks the sign-in revoked. Safe on nil.
func (b *intelBridge) hostedClient(timeout time.Duration) *bskg.Client {
	url, key := b.hostedTarget()
	return bskg.New(bskg.Config{URL: url, Key: key, Timeout: timeout, OnUnauthorized: b.markRevoked})
}

// markRevoked is the OnUnauthorized callback of hosted clients. It runs off the
// calling goroutine because MarkRevoked takes the service lock and calls
// onChange, which rebuilds those clients. Safe on nil.
func (b *intelBridge) markRevoked() {
	if b == nil || b.svc == nil {
		return
	}
	go b.svc.MarkRevoked(context.Background())
}

// clearLegacyKey removes the per-install Graph key written by older sign-ins,
// only when the URL setting is the hosted default. An environment key stays.
func (b *intelBridge) clearLegacyKey(ctx context.Context) error {
	keys, _, _ := b.parts()
	if keys == nil {
		return nil
	}
	if strings.TrimRight(keys.State().URL, "/") != legacyHostedGraphURL {
		return nil
	}
	return keys.Remove(ctx)
}

// switchMode moves the CVE mode from db to both, only when it is db now, and
// writes the audit row (Requirement 12.6).
func (b *intelBridge) switchMode(ctx context.Context) error {
	_, _, m := b.parts()
	if m == nil || m.Mode() != cvesource.ModeDB {
		return nil
	}
	_, err := m.SetModeAudited(ctx, string(cvesource.ModeBoth), intelActor)
	return err
}

// Start uses the bound listener's base, not the one in Deps (which is fixed
// before the listener exists). No base answers callback_unreachable.
func (b *intelBridge) Start(string) (string, error) {
	b.mu.Lock()
	base := b.base
	b.mu.Unlock()
	return b.svc.Start(base)
}
func (b *intelBridge) Callback(ctx context.Context, state, code string) error {
	return b.svc.Callback(ctx, state, code)
}
func (b *intelBridge) DeviceStart(ctx context.Context) (intellogin.DeviceStart, error) {
	return b.svc.DeviceStart(ctx)
}
func (b *intelBridge) DevicePoll(ctx context.Context) (intellogin.DevicePoll, error) {
	return b.svc.DevicePoll(ctx)
}
func (b *intelBridge) Status(ctx context.Context) (intellogin.Status, error) {
	return b.svc.Status(ctx)
}
func (b *intelBridge) Disconnect(ctx context.Context) (bool, error) { return b.svc.Disconnect(ctx) }

var (
	_ httpapi.IntelLogin = (*intelBridge)(nil)
	_ modeSetter         = (*cvesource.DB)(nil)
)

// intelRedirectBase returns http://<loopback IP literal>:<port> for a bound
// loopback address, or "" otherwise (wildcard or non-loopback binds).
func intelRedirectBase(a net.Addr) string {
	t, ok := a.(*net.TCPAddr)
	if !ok || t.IP == nil || !t.IP.IsLoopback() || t.Port == 0 {
		return ""
	}
	return "http://" + net.JoinHostPort(t.IP.String(), strconv.Itoa(t.Port))
}
