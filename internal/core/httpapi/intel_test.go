package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/bskgkey"
	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/intellogin"
	"github.com/dhana0123/bellu-code/internal/intellogin/intellogintest"
)

const intelTToken = "intel-test-api-token"

// intelTMem is an in-memory vault shared by the Intel entries and the BSKG key.
type intelTMem struct {
	mu sync.Mutex
	m  map[string]string
}

func (v *intelTMem) get(k string) (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, ok := v.m[k]
	return s, ok
}
func (v *intelTMem) put(k, s string) { v.mu.Lock(); v.m[k] = s; v.mu.Unlock() }
func (v *intelTMem) del(k string)    { v.mu.Lock(); delete(v.m, k); v.mu.Unlock() }

// intelTEntries implements intellogin.Vault.
type intelTEntries struct{ *intelTMem }

func (v intelTEntries) Get(_ context.Context, e string) (string, bool, error) {
	s, ok := v.get(e)
	return s, ok, nil
}
func (v intelTEntries) Put(_ context.Context, e, s string) error { v.put(e, s); return nil }
func (v intelTEntries) Delete(_ context.Context, e string) error { v.del(e); return nil }

// intelTKeyVault implements bskgkey.Vault.
type intelTKeyVault struct{ *intelTMem }

func (v intelTKeyVault) Get(context.Context) (string, bool) { return v.get(config.BSKGVaultEntry) }
func (v intelTKeyVault) Put(_ context.Context, k string) error {
	v.put(config.BSKGVaultEntry, k)
	return nil
}
func (v intelTKeyVault) Delete(context.Context) error { v.del(config.BSKGVaultEntry); return nil }

type intelTClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *intelTClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *intelTClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type intelTEnv struct {
	t     *testing.T
	fake  *intellogintest.Server
	srv   *httptest.Server
	vault *intelTMem
	keys  *bskgkey.Manager
	clock *intelTClock
	svc   *intellogin.Service
	// applied counts the clients pushed to the Graph_Mode consumer.
	mu      sync.Mutex
	applied int
}

// intelTNew builds a Core over a real Service, the fake Intel server, an
// in-memory vault and a real key Manager. envKey is the environment key.
// redirect "auto" uses the listener address; any other value is used as is.
func intelTNew(t *testing.T, envKey, redirect string) *intelTEnv {
	t.Helper()
	e := &intelTEnv{
		t: t, fake: intellogintest.New(), vault: &intelTMem{m: map[string]string{}},
		clock: &intelTClock{t: time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)},
	}
	t.Cleanup(e.fake.Close)
	e.keys = bskgkey.New(config.CVE{BSKGURL: "http://127.0.0.1:1", BSKGKey: config.Secret(envKey)},
		func(*bskg.Client) { e.mu.Lock(); e.applied++; e.mu.Unlock() })
	if err := e.keys.AttachVault(context.Background(), intelTKeyVault{e.vault}); err != nil {
		t.Fatal(err)
	}
	svc, err := intellogin.NewService(intellogin.Options{
		IntelURL: e.fake.URL, Vault: intelTEntries{e.vault},

		Now: e.clock.Now, DeviceName: "test-device",
	})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc

	e.srv = httptest.NewUnstartedServer(nil)
	if redirect == "auto" {
		redirect = "http://" + e.srv.Listener.Addr().String()
	}
	dir := t.TempDir()
	db, err := session.Open(context.Background(), filepath.Join(dir, "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	bus := event.New()
	c := NewCore(Deps{
		Store: session.NewStore(db, bus), Bus: bus, ProjectDir: dir, Home: dir, Version: "1.2.3",
		IntelLogin: svc, IntelRedirectBase: redirect,
	})
	mux := http.NewServeMux()
	auth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+intelTToken {
				WriteError(w, &codedError{code: CodeUnauthorized, message: "unauthorized"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	if err := c.MountCore(mux, auth); err != nil {
		t.Fatal(err)
	}
	e.srv.Config.Handler = mux
	e.srv.Start()
	t.Cleanup(e.srv.Close)
	return e
}

// req sends a request to the Core. authed adds the API token.
func (e *intelTEnv) req(method, path string, authed bool) (int, http.Header, string) {
	e.t.Helper()
	r, err := http.NewRequest(method, e.srv.URL+path, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	if authed {
		r.Header.Set("Authorization", "Bearer "+intelTToken)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

func (e *intelTEnv) status() (map[string]any, string) {
	e.t.Helper()
	code, _, body := e.req("GET", "/api/intel/status", true)
	if code != 200 {
		e.t.Fatalf("status: %d %s", code, body)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		e.t.Fatal(err)
	}
	return m, body
}

// popupConnect runs start → authorize on the fake → callback on the Core.
func (e *intelTEnv) popupConnect() {
	e.t.Helper()
	code, _, body := e.req("POST", "/api/intel/connect/start", true)
	if code != 200 {
		e.t.Fatalf("start: %d %s", code, body)
	}
	var s IntelConnectStart
	if err := json.Unmarshal([]byte(body), &s); err != nil || s.URL == "" {
		e.t.Fatalf("start body %q: %v", body, err)
	}
	if !strings.HasPrefix(s.URL, e.fake.URL+"/oauth/authorize?") {
		e.t.Fatalf("authorize url = %q", s.URL)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Get(s.URL)
	if err != nil {
		e.t.Fatal(err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(loc, e.srv.URL+"/api/intel/callback?") {
		e.t.Fatalf("authorize: %d location %q", resp.StatusCode, loc)
	}
	// The browser follows the redirect without the API token.
	cc, hdr, page := e.req("GET", strings.TrimPrefix(loc, e.srv.URL), false)
	if cc != 200 || !strings.Contains(page, intelPageDone) {
		e.t.Fatalf("callback: %d %s", cc, page)
	}
	if hdr.Get("Cache-Control") != "no-store" || hdr.Get("Referrer-Policy") != "no-referrer" {
		e.t.Fatalf("callback headers: %v", hdr)
	}
}

// intelTSecrets are values that must never appear in a status body.
func (e *intelTEnv) assertNoSecrets(body string) {
	e.t.Helper()
	for _, rt := range e.vault.m {
		if strings.Contains(body, rt) {
			e.t.Fatalf("body leaks a vault value: %s", body)
		}
	}
	for _, bad := range []string{intellogintest.DefaultKey, "brt_", "bat_", "code_", "dc_", "refresh", "token", "apiKey"} {
		if strings.Contains(body, bad) {
			e.t.Fatalf("body contains %q: %s", bad, body)
		}
	}
}

func (e *intelTEnv) wantConnected() {
	e.t.Helper()
	m, body := e.status()
	at, _ := e.vault.get(intellogin.EntryAccessToken)
	if len(at) < 4 {
		e.t.Fatal("access token not in vault")
	}
	want := map[string]any{
		"state": "connected", "connected": true, "email": intellogintest.DefaultEmail,
		"name": intellogintest.DefaultName, "intelUrl": e.fake.URL, "keyLast4": at[len(at)-4:],
	}
	if len(m) != len(want) {
		e.t.Fatalf("status shape: %s", body)
	}
	for k, v := range want {
		if m[k] != v {
			e.t.Fatalf("status[%s] = %v, want %v (%s)", k, m[k], v, body)
		}
	}
	e.assertNoSecrets(body)
	if k, ok := e.vault.get(intellogin.EntryRefreshToken); !ok || k == "" {
		e.t.Fatal("refresh token not in vault")
	}
	acct, ok := e.vault.get(intellogin.EntryAccount)
	if !ok || !strings.Contains(acct, intellogintest.DefaultEmail) || strings.Contains(acct, intellogintest.DefaultKey) {
		e.t.Fatalf("account entry = %q", acct)
	}
}

func (e *intelTEnv) wantCleared() {
	e.t.Helper()
	for _, k := range []string{intellogin.EntryRefreshToken, intellogin.EntryAccessToken, intellogin.EntryAccount} {
		if _, ok := e.vault.get(k); ok {
			e.t.Fatalf("vault entry %s still present", k)
		}
	}
}

func TestIntelPopupConnect(t *testing.T) {
	e := intelTNew(t, "", "auto")
	m, _ := e.status()
	if m["state"] != "disconnected" || m["connected"] != false {
		t.Fatalf("initial status = %v", m)
	}
	e.popupConnect()
	e.wantConnected()

	// The state is single use: replaying the callback fails with the fixed page.
	e.req("GET", "/api/intel/callback?state=x&code=y", false)
	code, _, page := e.req("GET", "/api/intel/callback?state=x&code=y", false)
	if code != 400 || !strings.Contains(page, intelPageFailed) || strings.Contains(page, "state=x") {
		t.Fatalf("bad callback: %d %s", code, page)
	}
	e.wantConnected()
}

func TestIntelDeviceConnect(t *testing.T) {
	e := intelTNew(t, "", "auto")
	code, _, body := e.req("POST", "/api/intel/device/start", true)
	if code != 200 {
		t.Fatalf("device start: %d %s", code, body)
	}
	var ds intellogin.DeviceStart
	if err := json.Unmarshal([]byte(body), &ds); err != nil {
		t.Fatal(err)
	}
	if ds.UserCode != "ABCD-EFGH" || ds.Interval != intellogintest.DeviceInterval || ds.VerificationURIComplete == "" {
		t.Fatalf("device start = %+v", ds)
	}
	if strings.Contains(body, "dc_") || strings.Contains(body, "device_code") || strings.Contains(body, "deviceCode") {
		t.Fatalf("device code leaked: %s", body)
	}
	poll := func() string {
		code, _, b := e.req("POST", "/api/intel/device/poll", true)
		if code != 200 {
			t.Fatalf("poll: %d %s", code, b)
		}
		var p intellogin.DevicePoll
		if err := json.Unmarshal([]byte(b), &p); err != nil {
			t.Fatal(err)
		}
		return p.Result
	}
	if r := poll(); r != intellogin.ResultPending {
		t.Fatalf("first poll = %s", r)
	}
	e.fake.ApproveDevice()
	// Sooner than the interval: answered locally, Intel is not contacted.
	n := e.fake.Count("/oauth/token")
	if r := poll(); r != intellogin.ResultPending || e.fake.Count("/oauth/token") != n {
		t.Fatal("poll within interval must be pending without contacting Intel")
	}
	e.clock.Advance(time.Duration(ds.Interval) * time.Second)
	if r := poll(); r != intellogin.ResultConnected {
		t.Fatalf("poll after approval = %s", r)
	}
	e.wantConnected()
	// No pending flow any more.
	if r := poll(); r != intellogin.ResultExpired {
		t.Fatalf("poll without flow = %s", r)
	}
}

func TestIntelDeviceStartIntelDown(t *testing.T) {
	e := intelTNew(t, "", "auto")
	e.fake.FailDevice(500)
	code, _, body := e.req("POST", "/api/intel/device/start", true)
	if code != 502 || !strings.Contains(body, CodeIntelUnreachable) || strings.Contains(body, "server_error") {
		t.Fatalf("device start: %d %s", code, body)
	}
}

func TestIntelCallbackUnreachable(t *testing.T) {
	for _, base := range []string{"", "http://192.168.1.5:4096", "https://127.0.0.1:4096", "http://127.0.0.1"} {
		e := intelTNew(t, "", base)
		code, _, body := e.req("POST", "/api/intel/connect/start", true)
		var eb ErrorBody
		if err := json.Unmarshal([]byte(body), &eb); err != nil {
			t.Fatal(err)
		}
		if code != 409 || eb.Error.Code != CodeCallbackUnreachable {
			t.Fatalf("base %q: %d %s", base, code, body)
		}
		if n := e.fake.Count("/oauth/authorize"); n != 0 {
			t.Fatalf("base %q: Intel contacted", base)
		}
		// The device flow still works.
		if code, _, b := e.req("POST", "/api/intel/device/start", true); code != 200 {
			t.Fatalf("base %q: device start %d %s", base, code, b)
		}
	}
}

func TestIntelRouteAuth(t *testing.T) {
	e := intelTNew(t, "", "auto")
	for _, r := range []struct{ method, path string }{
		{"POST", "/api/intel/connect/start"},
		{"POST", "/api/intel/device/start"},
		{"POST", "/api/intel/device/poll"},
		{"GET", "/api/intel/status"},
		{"DELETE", "/api/intel/connection"},
	} {
		if code, _, body := e.req(r.method, r.path, false); code != 401 {
			t.Fatalf("%s %s without token: %d %s", r.method, r.path, code, body)
		}
	}
	// The callback answers without the token, and a failure is the fixed page.
	code, hdr, page := e.req("GET", "/api/intel/callback?state=nope&code=nope", false)
	if code != 400 || !strings.Contains(page, intelPageFailed) || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
		t.Fatalf("callback: %d %v %s", code, hdr, page)
	}
	if strings.Contains(page, "nope") || strings.Contains(page, "<script") {
		t.Fatalf("failure page echoes input or has a script: %s", page)
	}
	if e.fake.Count("/oauth/token") != 0 {
		t.Fatal("unknown state must not reach Intel")
	}
}

func TestIntelHourlyVerifyRevoked(t *testing.T) {
	e := intelTNew(t, "", "auto")
	e.popupConnect()

	// Within the hour no refresh happens.
	e.clock.Advance(intellogin.VerifyInterval - time.Minute)
	before := e.fake.Count("/oauth/token")
	e.wantConnected()
	if e.fake.Count("/oauth/token") != before {
		t.Fatal("status refreshed before an hour")
	}

	// After an hour a healthy grant stays connected.
	e.clock.Advance(2 * time.Minute)
	e.wantConnected()
	if e.fake.Count("/oauth/token") != before+1 {
		t.Fatalf("expected one refresh, got %d", e.fake.Count("/oauth/token")-before)
	}

	// After another hour a revoked grant reports revoked and clears everything.
	e.fake.RevokeGrants()
	e.clock.Advance(intellogin.VerifyInterval + time.Minute)
	m, body := e.status()
	if m["state"] != "revoked" || m["connected"] != false || m["email"] != "" {
		t.Fatalf("status = %s", body)
	}
	e.assertNoSecrets(body)
	e.wantCleared()
	if e.keys.Key() != "" {
		t.Fatal("install key still applied after revoke")
	}
	if m, _ := e.status(); m["state"] != "revoked" {
		t.Fatalf("revoked state not kept: %v", m)
	}
}

func TestIntelVerifyNetworkFailureKeepsConnection(t *testing.T) {
	e := intelTNew(t, "", "auto")
	e.popupConnect()
	e.fake.FailToken(500)
	e.clock.Advance(intellogin.VerifyInterval + time.Minute)
	e.wantConnected()
}

func TestIntelDisconnect(t *testing.T) {
	e := intelTNew(t, "", "auto")
	e.popupConnect()
	rt, _ := e.vault.get(intellogin.EntryRefreshToken)

	code, _, body := e.req("DELETE", "/api/intel/connection", true)
	if code != 200 || !strings.Contains(body, `"upstreamRevoked":true`) {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	if got := e.fake.Revoked(); len(got) != 1 || got[0] != rt {
		t.Fatalf("revoked at Intel = %v", got)
	}
	e.wantCleared()
	if e.keys.Key() != "" {
		t.Fatal("install key not removed")
	}
	if m, _ := e.status(); m["state"] != "disconnected" {
		t.Fatalf("status = %v", m)
	}
}

func TestIntelDisconnectWithEnvKey(t *testing.T) {
	const envKey = "bskg_env_key_9999"
	e := intelTNew(t, envKey, "auto")
	if e.keys.Key() != envKey {
		t.Fatal("env key not in use at start")
	}
	e.popupConnect()
	e.fake.FailRevoke(500) // upstream failure must not block local clearing
	code, _, body := e.req("DELETE", "/api/intel/connection", true)
	if code != 200 || !strings.Contains(body, `"upstreamRevoked":false`) {
		t.Fatalf("disconnect: %d %s", code, body)
	}
	e.wantCleared()
	if e.keys.Key() != envKey {
		t.Fatalf("env key must stay in use after disconnect")
	}
	if st := e.keys.State(); !st.Configured || st.Persistent {
		t.Fatalf("key state = %+v", st)
	}
	if m, _ := e.status(); m["state"] != "disconnected" {
		t.Fatalf("status = %v", m)
	}
}
