package intellogin

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

const (
	// VerifyInterval is how long a Connection stays unverified before Status refreshes it.
	VerifyInterval = time.Hour
	// verifyRetry spaces refresh attempts while Intel is unreachable.
	verifyRetry = time.Minute
	// legacyRevokeTimeout bounds the best-effort revoke of a legacy refresh token.
	legacyRevokeTimeout = 5 * time.Second
)

// Service errors. They carry no codes, tokens or state values.
var (
	// ErrCallbackUnreachable means the server is not on a loopback address, so
	// Intel cannot redirect the browser to it. The HTTP layer answers 409
	// callback_unreachable.
	ErrCallbackUnreachable = errors.New("intel: callback_unreachable")
	// ErrConnectFailed is the one error Callback returns for an unknown,
	// expired or used state, a failed exchange or a failed store.
	ErrConnectFailed = errors.New("intel: connect_failed")
	// ErrNotConfigured is returned by NewService for missing dependencies.
	ErrNotConfigured = errors.New("intel: service not configured")
)

// Device poll results.
const (
	ResultPending   = "pending"
	ResultConnected = "connected"
	ResultDenied    = "denied"
	ResultExpired   = "expired"
)

// Connection states reported by Status.
const (
	StateDisconnected = "disconnected"
	StateConnected    = "connected"
	StateRevoked      = "revoked"
)

// Status is the wire shape of GET /api/intel/status. It holds no secret.
type Status struct {
	State     string `json:"state"`
	Connected bool   `json:"connected"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	IntelURL  string `json:"intelUrl"`
	KeyLast4  string `json:"keyLast4"`
}

// DeviceStart is the wire shape of device/start. The device code is not in it.
type DeviceStart struct {
	UserCode                string `json:"userCode"`
	VerificationURI         string `json:"verificationUri"`
	VerificationURIComplete string `json:"verificationUriComplete"`
	ExpiresIn               int    `json:"expiresIn"`
	Interval                int    `json:"interval"`
}

// DevicePoll is the wire shape of device/poll.
type DevicePoll struct {
	Result string `json:"result"`
}

// Options holds the Service dependencies.
type Options struct {
	// IntelURL is the Intel base URL.
	IntelURL string
	// HTTPClient is optional; see NewClient.
	HTTPClient *http.Client
	// Vault stores the refresh token and account record.
	Vault Vault
	// OnChange is called after the stored tokens change (connect, refresh,
	// disconnect, revoke) so that caches built from AccessToken refresh.
	// Optional. It runs after the Service lock is released, so it may call
	// Status (the CVE source resolver does, through IntelValid).
	OnChange func(ctx context.Context)
	// ClearLegacyKey deletes the per-install Graph key that older sign-ins
	// wrote (cve/bskg_api_key), when its URL setting is the hosted default.
	// Optional; called when a legacy Connection is migrated.
	ClearLegacyKey func(ctx context.Context) error
	// SwitchMode moves the CVE mode from db to both (Requirement 12.6). It
	// decides whether a change is needed. Optional; its error is ignored.
	SwitchMode func(ctx context.Context) error
	// Now is the clock. Nil uses time.Now.
	Now func() time.Time
	// DeviceName is the label sent to Intel. Empty uses "Bellu Code on <hostname>".
	DeviceName string
}

// Service runs the Intel login flows and owns the single Connection.
type Service struct {
	o      Options
	client *Client
	store  *Store
	flows  *Flows

	mu          sync.Mutex // serializes Connection changes
	revoked     bool
	lastAttempt time.Time
	dirty       bool // a change happened under mu; OnChange runs in unlock
}

// unlock releases s.mu and then runs OnChange when a change was recorded.
// OnChange must run outside the lock: it reaches Status through the CVE source
// resolver, and sync.Mutex is not reentrant.
func (s *Service) unlock(ctx context.Context) {
	fire := s.dirty
	s.dirty = false
	s.mu.Unlock()
	if fire && s.o.OnChange != nil {
		s.o.OnChange(context.WithoutCancel(ctx))
	}
}

// NewService validates o and returns a Service.
func NewService(o Options) (*Service, error) {
	if o.Vault == nil {
		return nil, ErrNotConfigured
	}
	c, err := NewClient(o.IntelURL, o.HTTPClient)
	if err != nil {
		return nil, err
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.DeviceName == "" {
		h, _ := os.Hostname()
		if h == "" {
			h = "unknown"
		}
		o.DeviceName = "Bellu Code on " + h
	}
	return &Service{o: o, client: c, store: NewStore(o.Vault), flows: NewFlows(o.Now)}, nil
}

// Start begins a popup login. redirectBase is the scheme, host and port the
// server listens on, for example "http://127.0.0.1:4096". It returns the
// authorize URL, or ErrCallbackUnreachable when the host is not loopback.
func (s *Service) Start(redirectBase string) (string, error) {
	redirect, ok := loopbackRedirect(redirectBase)
	if !ok {
		return "", ErrCallbackUnreachable
	}
	verifier, err := NewVerifier()
	if err != nil {
		return "", err
	}
	state, err := NewState()
	if err != nil {
		return "", err
	}
	u, err := s.client.AuthorizeURL(redirect, ChallengeS256(verifier), state, s.o.DeviceName)
	if err != nil {
		return "", err
	}
	s.flows.PutState(state, verifier, redirect)
	return u, nil
}

// loopbackRedirect builds the redirect URI from base. Only http with host
// 127.0.0.1 or ::1 and an explicit port qualifies, as Intel accepts only that.
func loopbackRedirect(base string) (string, bool) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil {
		return "", false
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip == nil || !(host == "127.0.0.1" || host == "::1") {
		return "", false
	}
	if u.Port() == "" {
		return "", false
	}
	return "http://" + net.JoinHostPort(host, u.Port()) + CallbackPath, true
}

// Callback completes a popup login. Every failure returns ErrConnectFailed.
func (s *Service) Callback(ctx context.Context, state, code string) error {
	p, ok := s.flows.Take(state)
	if !ok || code == "" {
		return ErrConnectFailed
	}
	t, err := s.client.ExchangeCode(ctx, code, p.Verifier, p.RedirectURI)
	if err != nil {
		return ErrConnectFailed
	}
	if err := s.finish(ctx, t); err != nil {
		return ErrConnectFailed
	}
	return nil
}

// DeviceStart requests a device code. A pending flow is replaced.
func (s *Service) DeviceStart(ctx context.Context) (DeviceStart, error) {
	a, err := s.client.DeviceStart(ctx, s.o.DeviceName)
	if err != nil {
		return DeviceStart{}, err
	}
	s.flows.SetDevice(a)
	d, _ := s.flows.Device()
	return DeviceStart{
		UserCode:                a.UserCode,
		VerificationURI:         a.VerificationURI,
		VerificationURIComplete: a.VerificationURIComplete,
		ExpiresIn:               a.ExpiresIn,
		Interval:                int(d.Interval / time.Second),
	}, nil
}

// DevicePoll checks the pending device flow. It contacts Intel at most once
// per interval; a call sooner than that answers pending. With no pending flow
// the result is expired. Errors from Intel that do not end the flow are
// returned and the flow stays pending.
func (s *Service) DevicePoll(ctx context.Context) (DevicePoll, error) {
	d, ok := s.flows.TryPoll()
	if !ok {
		if _, live := s.flows.Device(); live {
			return DevicePoll{ResultPending}, nil
		}
		return DevicePoll{ResultExpired}, nil
	}
	t, err := s.client.DeviceToken(ctx, d.DeviceCode)
	switch {
	case err == nil:
		s.flows.ClearDevice()
		if err := s.finish(ctx, t); err != nil {
			return DevicePoll{}, ErrConnectFailed
		}
		return DevicePoll{ResultConnected}, nil
	case errors.Is(err, ErrAuthorizationPending):
		return DevicePoll{ResultPending}, nil
	case errors.Is(err, ErrSlowDown):
		s.flows.SlowDown()
		return DevicePoll{ResultPending}, nil
	case errors.Is(err, ErrAccessDenied):
		s.flows.ClearDevice()
		return DevicePoll{ResultDenied}, nil
	case errors.Is(err, ErrExpiredToken), errors.Is(err, ErrInvalidGrant):
		s.flows.ClearDevice()
		return DevicePoll{ResultExpired}, nil
	}
	return DevicePoll{}, err
}

// finish stores a first-issue token response. On a failure after the vault
// write, the new grant is revoked upstream on a best effort basis and the
// previous Connection is restored.
func (s *Service) finish(ctx context.Context, t Tokens) error {
	if t.AccessToken == "" || t.RefreshToken == "" {
		return ErrBadResponse
	}
	if err := s.save(ctx, t); err != nil {
		return err
	}
	if s.o.SwitchMode != nil {
		_ = s.o.SwitchMode(ctx)
	}
	return nil
}

// save stores the tokens under s.mu. OnChange runs after the lock is released.
func (s *Service) save(ctx context.Context, t Tokens) error {
	s.mu.Lock()
	defer s.unlock(ctx)
	now := s.o.Now()
	conn := Connection{
		Email: t.Account.Email, Name: t.Account.Name, IntelURL: s.client.base,
		VerifiedAt: now, KeyLast4: last4(t.AccessToken),
	}
	if err := s.store.Save(ctx, t.RefreshToken, t.AccessToken, conn); err != nil {
		s.revokeQuiet(ctx, t.RefreshToken)
		return err
	}
	s.revoked = false
	s.changed()
	return nil
}

// changed records that OnChange is due. Caller holds s.mu; unlock fires it.
func (s *Service) changed() {
	s.dirty = true
}

// AccessToken returns the stored access token, or "" when not connected.
func (s *Service) AccessToken(ctx context.Context) string {
	v, ok, err := s.store.AccessToken(ctx)
	if err != nil || !ok {
		return ""
	}
	return v
}

// MarkRevoked clears the Intel entries and reports revoked from now on. It is
// called when the gateway rejects the access token.
func (s *Service) MarkRevoked(ctx context.Context) {
	s.mu.Lock()
	defer s.unlock(ctx)
	s.markRevoked(ctx)
}

func (s *Service) revokeQuiet(ctx context.Context, token string) {
	rc, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
	defer cancel()
	_ = s.client.Revoke(rc, token)
}

func last4(k string) string {
	if len(k) <= 4 {
		return ""
	}
	return k[len(k)-4:]
}

// Status returns the Connection state. When the Connection was last verified
// more than VerifyInterval ago it is refreshed first. An invalid_grant answer
// clears the Connection and reports revoked. A network failure keeps the
// Connection and is retried after a minute.
func (s *Service) Status(ctx context.Context) (Status, error) {
	s.mu.Lock()
	defer s.unlock(ctx)
	c, ok, err := s.store.Connection(ctx)
	if err != nil {
		return Status{}, err
	}
	if !ok {
		if s.revoked {
			return Status{State: StateRevoked}, nil
		}
		return Status{State: StateDisconnected}, nil
	}
	if _, has, _ := s.store.AccessToken(ctx); !has {
		s.migrateLegacy(ctx)
		return Status{State: StateRevoked}, nil
	}
	now := s.o.Now()
	if now.Sub(c.VerifiedAt) >= VerifyInterval && (s.lastAttempt.IsZero() || now.Sub(s.lastAttempt) >= verifyRetry) {
		s.lastAttempt = now
		c = s.verify(ctx, c, now)
		if s.revoked {
			return Status{State: StateRevoked}, nil
		}
	}
	return Status{
		State: StateConnected, Connected: true,
		Email: c.Email, Name: c.Name, IntelURL: c.IntelURL, KeyLast4: c.KeyLast4,
	}, nil
}

// verify refreshes the token. Caller holds s.mu.
func (s *Service) verify(ctx context.Context, c Connection, now time.Time) Connection {
	rt, ok, err := s.store.RefreshToken(ctx)
	if err != nil {
		return c
	}
	if !ok {
		s.markRevoked(ctx)
		return c
	}
	t, err := s.client.Refresh(ctx, rt)
	if errors.Is(err, ErrInvalidGrant) {
		s.markRevoked(ctx)
		return c
	}
	if err != nil {
		return c
	}
	c.VerifiedAt = now
	c.KeyLast4 = last4(t.AccessToken)
	if s.store.SaveTokens(ctx, t.RefreshToken, t.AccessToken) == nil {
		if b, e := json.Marshal(c); e == nil {
			_ = s.store.v.Put(ctx, EntryAccount, string(b))
		}
		s.changed()
	}
	return c
}

// migrateLegacy handles a Connection written before access tokens were
// stored: it clears the entries, revokes the old refresh token (best effort,
// 5 s), removes the old per-install Graph key and reports revoked. Caller
// holds s.mu.
func (s *Service) migrateLegacy(ctx context.Context) {
	lc := context.WithoutCancel(ctx)
	rt, ok, _ := s.store.RefreshToken(lc)
	_ = s.store.Clear(lc)
	s.revoked = true
	if ok && rt != "" {
		rc, cancel := context.WithTimeout(lc, legacyRevokeTimeout)
		_ = s.client.Revoke(rc, rt)
		cancel()
	}
	if s.o.ClearLegacyKey != nil {
		_ = s.o.ClearLegacyKey(lc)
	}
	s.changed()
}

func (s *Service) markRevoked(ctx context.Context) {
	lc := context.WithoutCancel(ctx)
	_ = s.store.Clear(lc)
	s.revoked = true
	s.changed()
}

// Disconnect revokes the refresh token at Intel, then clears the three Vault
// entries and any pending flow, whatever the upstream outcome. It
// returns whether Intel confirmed the revocation. A local clearing failure is
// returned as the error after all clearing steps were tried.
func (s *Service) Disconnect(ctx context.Context) (upstreamRevoked bool, err error) {
	s.mu.Lock()
	defer s.unlock(ctx)
	if rt, ok, gerr := s.store.RefreshToken(ctx); gerr == nil && ok && rt != "" {
		upstreamRevoked = s.client.Revoke(ctx, rt) == nil
	}
	lc := context.WithoutCancel(ctx)
	e1 := s.store.Clear(lc)
	s.changed()
	s.flows.ClearDevice()
	s.revoked = false
	s.lastAttempt = time.Time{}
	return upstreamRevoked, e1
}
