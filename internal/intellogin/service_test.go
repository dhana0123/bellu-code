package intellogin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/intellogin/intellogintest"
)

type harness struct {
	t     *testing.T
	fake  *intellogintest.Server
	svc   *Service
	vault *fakeVault
	clk   *clock
	key   string
	mode  int
	clear int
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, fake: intellogintest.New(), vault: newFakeVault(), clk: newClock()}
	t.Cleanup(h.fake.Close)
	svc, err := NewService(Options{
		IntelURL: h.fake.URL,
		Vault:    h.vault,
		OnChange: func(ctx context.Context) {
			h.key = ""
			if h.svc != nil {
				h.key = h.svc.AccessToken(ctx)
			}
			if h.key == "" {
				h.clear++
			}
		},
		SwitchMode: func(context.Context) error { h.mode++; return nil },
		Now:        h.clk.now,
		DeviceName: "Bellu Code on test",
	})
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	return h
}

// authorize follows the authorize URL once and returns state and code from the redirect.
func (h *harness) authorize(u string) (state, code string) {
	h.t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(u)
	if err != nil {
		h.t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || resp.StatusCode != http.StatusFound {
		h.t.Fatalf("status %d loc %v", resp.StatusCode, err)
	}
	q := loc.Query()
	return q.Get("state"), q.Get("code")
}

func (h *harness) connect() {
	h.t.Helper()
	u, err := h.svc.Start("http://127.0.0.1:4096")
	if err != nil {
		h.t.Fatal(err)
	}
	st, code := h.authorize(u)
	if err := h.svc.Callback(context.Background(), st, code); err != nil {
		h.t.Fatal(err)
	}
}

func TestPopupConnect(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	u, err := h.svc.Start("http://127.0.0.1:4096")
	if err != nil {
		t.Fatal(err)
	}
	pu, _ := url.Parse(u)
	if q := pu.Query(); q.Get("redirect_uri") != "http://127.0.0.1:4096"+CallbackPath ||
		q.Get("code_challenge_method") != "S256" || q.Get("device_name") != "Bellu Code on test" {
		t.Fatalf("query %v", q)
	}
	state, code := h.authorize(u)
	if err := h.svc.Callback(ctx, state, code); err != nil {
		t.Fatal(err)
	}
	if h.key == "" || h.mode != 1 {
		t.Fatalf("key %q mode %d", h.key, h.mode)
	}
	st, err := h.svc.Status(ctx)
	if err != nil || !st.Connected || st.State != StateConnected || st.Email != intellogintest.DefaultEmail ||
		st.KeyLast4 != last4(h.key) || st.IntelURL != h.fake.URL {
		t.Fatalf("%+v %v", st, err)
	}
	if _, ok, _ := h.svc.store.RefreshToken(ctx); !ok {
		t.Fatal("refresh token not stored")
	}
	// state is single use
	if err := h.svc.Callback(ctx, state, code); !errors.Is(err, ErrConnectFailed) {
		t.Fatalf("replay: %v", err)
	}
}

func TestCallbackFailures(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if err := h.svc.Callback(ctx, "nope", "code"); !errors.Is(err, ErrConnectFailed) {
		t.Fatal(err)
	}
	u, _ := h.svc.Start("http://127.0.0.1:4096")
	st, code := h.authorize(u)
	h.clk.add(StateTTL + time.Second)
	if err := h.svc.Callback(ctx, st, code); !errors.Is(err, ErrConnectFailed) {
		t.Fatalf("expired: %v", err)
	}
	// exchange failure leaves an earlier connection untouched
	h.connect()
	u, _ = h.svc.Start("http://127.0.0.1:4096")
	st, code = h.authorize(u)
	h.fake.FailToken(500)
	if err := h.svc.Callback(ctx, st, code); !errors.Is(err, ErrConnectFailed) {
		t.Fatal(err)
	}
	h.fake.FailToken(0)
	if s, _ := h.svc.Status(ctx); !s.Connected {
		t.Fatalf("%+v", s)
	}
	// vault write failure revokes the new grant and restores the old connection
	oldRT, _, _ := h.svc.store.RefreshToken(ctx)
	u, _ = h.svc.Start("http://127.0.0.1:4096")
	st, code = h.authorize(u)
	h.vault.failPut[EntryAccessToken] = true
	if err := h.svc.Callback(ctx, st, code); !errors.Is(err, ErrConnectFailed) {
		t.Fatal(err)
	}
	if rt, _, _ := h.svc.store.RefreshToken(ctx); rt != oldRT {
		t.Fatal("old refresh token not restored")
	}
	if len(h.fake.Revoked()) != 1 {
		t.Fatalf("revoked %v", h.fake.Revoked())
	}
}

func TestStartRequiresLoopback(t *testing.T) {
	h := newHarness(t)
	for _, base := range []string{
		"http://192.168.1.5:4096", "http://example.com:4096", "https://127.0.0.1:4096",
		"http://0.0.0.0:4096", "http://localhost:4096", "http://127.0.0.1", "", "://x",
	} {
		if _, err := h.svc.Start(base); !errors.Is(err, ErrCallbackUnreachable) {
			t.Errorf("%q: %v", base, err)
		}
	}
	u, err := h.svc.Start("http://[::1]:8080")
	if err != nil {
		t.Fatal(err)
	}
	pu, _ := url.Parse(u)
	if pu.Query().Get("redirect_uri") != "http://[::1]:8080"+CallbackPath {
		t.Fatal(pu.Query())
	}
	if h.svc.flows.Len() != 1 {
		t.Fatal("rejected starts must not store state")
	}
}

func TestDeviceConnect(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	d, err := h.svc.DeviceStart(ctx)
	if err != nil || d.UserCode == "" || d.VerificationURI == "" || d.Interval != 5 || d.ExpiresIn != 600 {
		t.Fatalf("%+v %v", d, err)
	}
	poll := func() string {
		t.Helper()
		r, err := h.svc.DevicePoll(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return r.Result
	}
	if poll() != ResultPending {
		t.Fatal("want pending")
	}
	// within the interval: pending without contacting Intel
	n := h.fake.Count("/oauth/token")
	if poll() != ResultPending || h.fake.Count("/oauth/token") != n {
		t.Fatal("poll within interval must not contact Intel")
	}
	// slow_down raises the interval to 10 s
	h.clk.add(6 * time.Second)
	h.fake.SlowDownNext(1)
	if poll() != ResultPending {
		t.Fatal("slow_down should read as pending")
	}
	h.clk.add(6 * time.Second)
	n = h.fake.Count("/oauth/token")
	poll()
	if h.fake.Count("/oauth/token") != n {
		t.Fatal("interval should be 10s after slow_down")
	}
	h.clk.add(5 * time.Second)
	h.fake.ApproveDevice()
	if poll() != ResultConnected {
		t.Fatal("want connected")
	}
	if h.key == "" || h.mode != 1 {
		t.Fatalf("key %q mode %d", h.key, h.mode)
	}
	if s, _ := h.svc.Status(ctx); !s.Connected {
		t.Fatalf("%+v", s)
	}
	// the flow is gone
	if poll() != ResultExpired {
		t.Fatal("no flow should read expired")
	}
}

func TestDeviceDeniedExpiredAndReplace(t *testing.T) {
	for name, tc := range map[string]struct {
		act  func(*intellogintest.Server)
		want string
	}{
		"denied":  {(*intellogintest.Server).DenyDevice, ResultDenied},
		"expired": {(*intellogintest.Server).ExpireDevice, ResultExpired},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			if _, err := h.svc.DeviceStart(ctx); err != nil {
				t.Fatal(err)
			}
			tc.act(h.fake)
			r, err := h.svc.DevicePoll(ctx)
			if err != nil || r.Result != tc.want {
				t.Fatalf("%+v %v", r, err)
			}
			if _, ok := h.svc.flows.Device(); ok {
				t.Fatal("flow should be cleared")
			}
			if h.key != "" {
				t.Fatal("key applied")
			}
		})
	}
	h := newHarness(t)
	ctx := context.Background()
	h.svc.DeviceStart(ctx)
	first, _ := h.svc.flows.Device()
	h.svc.DeviceStart(ctx)
	second, _ := h.svc.flows.Device()
	if first.DeviceCode == second.DeviceCode {
		t.Fatal("pending flow not replaced")
	}
	h.fake.FailDevice(500)
	if _, err := h.svc.DeviceStart(ctx); !errors.Is(err, ErrServer) {
		t.Fatal(err)
	}
}

func TestStatusShapeHasNoSecrets(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if s, _ := h.svc.Status(ctx); s != (Status{State: StateDisconnected}) {
		t.Fatalf("%+v", s)
	}
	h.connect()
	s, _ := h.svc.Status(ctx)
	rt, _, _ := h.svc.store.RefreshToken(ctx)
	for _, f := range []string{s.State, s.Email, s.Name, s.IntelURL, s.KeyLast4} {
		if strings.Contains(f, h.key) || strings.Contains(f, rt) {
			t.Fatalf("secret in %q", f)
		}
	}
	if s.Name != intellogintest.DefaultName || len(s.KeyLast4) != 4 {
		t.Fatalf("%+v", s)
	}
	if strings.Contains(h.vault.m[EntryAccount], h.key) {
		t.Fatal("key stored in account record")
	}
}

func TestDisconnect(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.connect()
	h.svc.DeviceStart(ctx)
	up, err := h.svc.Disconnect(ctx)
	if err != nil || !up || len(h.fake.Revoked()) != 1 {
		t.Fatalf("up=%v err=%v revoked=%v", up, err, h.fake.Revoked())
	}
	if len(h.vault.m) != 0 || h.key != "" {
		t.Fatalf("vault %v key %q", h.vault.m, h.key)
	}
	if _, ok := h.svc.flows.Device(); ok {
		t.Fatal("device flow kept")
	}
	if s, _ := h.svc.Status(ctx); s.State != StateDisconnected {
		t.Fatalf("%+v", s)
	}
}

func TestDisconnectClearsWhenRevokeFails(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.connect()
	h.fake.FailRevoke(500)
	up, err := h.svc.Disconnect(ctx)
	if err != nil || up {
		t.Fatalf("up=%v err=%v", up, err)
	}
	if len(h.vault.m) != 0 || h.key != "" || h.clear != 1 {
		t.Fatalf("vault %v key %q clear %d", h.vault.m, h.key, h.clear)
	}
	if s, _ := h.svc.Status(ctx); s.State != StateDisconnected || s.Connected {
		t.Fatalf("%+v", s)
	}
}

func TestVerifyRefreshesAfterAnHour(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.connect()
	rt0, _, _ := h.svc.store.RefreshToken(ctx)
	h.svc.Status(ctx)
	if h.fake.Count("/oauth/token") != 1 {
		t.Fatal("status within the hour must not contact Intel")
	}
	h.clk.add(VerifyInterval + time.Second)
	s, _ := h.svc.Status(ctx)
	rt1, _, _ := h.svc.store.RefreshToken(ctx)
	if !s.Connected || rt1 == rt0 || h.fake.Count("/oauth/token") != 2 {
		t.Fatalf("%+v rotated=%v", s, rt1 != rt0)
	}
	c, _, _ := h.svc.store.Connection(ctx)
	if !c.VerifiedAt.Equal(h.clk.now()) {
		t.Fatal("VerifiedAt not updated")
	}
	// network failure keeps the connection and is not retried at once
	h.clk.add(VerifyInterval + time.Second)
	h.fake.FailToken(500)
	if s, _ := h.svc.Status(ctx); !s.Connected {
		t.Fatalf("%+v", s)
	}
	n := h.fake.Count("/oauth/token")
	h.svc.Status(ctx)
	if h.fake.Count("/oauth/token") != n {
		t.Fatal("retried too soon")
	}
}

func TestVerifyInvalidGrantReportsRevoked(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.connect()
	h.fake.InvalidateRefresh(true)
	h.clk.add(VerifyInterval + time.Second)
	s, err := h.svc.Status(ctx)
	if err != nil || s.State != StateRevoked || s.Connected || s.Email != "" {
		t.Fatalf("%+v %v", s, err)
	}
	if len(h.vault.m) != 0 || h.key != "" {
		t.Fatalf("vault %v key %q", h.vault.m, h.key)
	}
	if s, _ := h.svc.Status(ctx); s.State != StateRevoked {
		t.Fatalf("stays revoked: %+v", s)
	}
	// reconnecting leaves the revoked state
	h.fake.InvalidateRefresh(false)
	h.connect()
	if s, _ := h.svc.Status(ctx); s.State != StateConnected {
		t.Fatalf("%+v", s)
	}
}

func TestNewServiceValidation(t *testing.T) {
	if _, err := NewService(Options{IntelURL: "https://x"}); !errors.Is(err, ErrNotConfigured) {
		t.Fatal(err)
	}
}

func TestAccessTokenEmptyWhenNotConnected(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if got := h.svc.AccessToken(ctx); got != "" {
		t.Fatalf("disconnected: %q", got)
	}
	h.connect()
	at := h.svc.AccessToken(ctx)
	if at == "" || at != h.vault.m[EntryAccessToken] || !strings.HasPrefix(at, "bat_") {
		t.Fatalf("connected: %q", at)
	}
	if _, err := h.svc.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if got := h.svc.AccessToken(ctx); got != "" {
		t.Fatalf("after disconnect: %q", got)
	}
}

func TestVerifyStoresRotatedAccessToken(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.connect()
	at0, rt0 := h.vault.m[EntryAccessToken], h.vault.m[EntryRefreshToken]
	h.clk.add(VerifyInterval + time.Second)
	s, _ := h.svc.Status(ctx)
	at1, rt1 := h.vault.m[EntryAccessToken], h.vault.m[EntryRefreshToken]
	if at1 == "" || at1 == at0 || rt1 == rt0 {
		t.Fatalf("not rotated: at %q->%q rt %q->%q", at0, at1, rt0, rt1)
	}
	if s.KeyLast4 != last4(at1) || h.key != at1 {
		t.Fatalf("KeyLast4 %q want %q, onChange key %q", s.KeyLast4, last4(at1), h.key)
	}
	c, _, _ := h.svc.store.Connection(ctx)
	if c.KeyLast4 != last4(at1) {
		t.Fatalf("stored KeyLast4 %q", c.KeyLast4)
	}
}

func TestDisconnectRevokesRefreshToken(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.connect()
	rt, at := h.vault.m[EntryRefreshToken], h.vault.m[EntryAccessToken]
	if _, err := h.svc.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if r := h.fake.Revoked(); len(r) != 1 || r[0] != rt || r[0] == at {
		t.Fatalf("revoked %v, want refresh token %q", r, rt)
	}
	for _, e := range []string{EntryRefreshToken, EntryAccessToken, EntryAccount} {
		if _, ok := h.vault.m[e]; ok {
			t.Fatalf("%s left", e)
		}
	}
}

func TestMarkRevokedClearsAndReportsRevoked(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.connect()
	before := h.clear
	h.svc.MarkRevoked(ctx)
	if len(h.vault.m) != 0 || h.svc.AccessToken(ctx) != "" || h.key != "" || h.clear != before+1 {
		t.Fatalf("vault %v key %q clear %d", h.vault.m, h.key, h.clear)
	}
	if s, _ := h.svc.Status(ctx); s.State != StateRevoked || s.Connected {
		t.Fatalf("%+v", s)
	}
	h.connect()
	if s, _ := h.svc.Status(ctx); s.State != StateConnected {
		t.Fatalf("%+v", s)
	}
}
