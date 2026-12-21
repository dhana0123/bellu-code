package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/auth"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/intellogin"
	"github.com/dhana0123/bellu-code/internal/intellogin/intellogintest"
)

func runIntel(t *testing.T, base string, args ...string) (int, string, string) {
	t.Helper()
	oldProbe, oldSleep := serverProbe, intelSleep
	t.Cleanup(func() { serverProbe, intelSleep = oldProbe, oldSleep })
	serverProbe = func(cliEnv, string) (string, string, error) { return base, "", nil }
	intelSleep = func(context.Context, time.Duration) error { return nil }
	var out, errb bytes.Buffer
	code := runCLI(append([]string{"intel"}, args...), cliEnv{stdout: &out, stderr: &errb, getenv: func(string) string { return "" }})
	return code, out.String(), errb.String()
}

func TestIntelNoServer(t *testing.T) {
	code, _, errs := runIntel(t, "", "status")
	if code != 1 || !strings.Contains(errs, "bellu serve") {
		t.Fatalf("code=%d err=%q", code, errs)
	}
}

func TestIntelLoginAndStatus(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/intel/device/start":
			w.Write([]byte(`{"userCode":"BCDF-GHJK","verificationUri":"https://i/device","verificationUriComplete":"https://i/device?c=1","expiresIn":600,"interval":5}`))
		case "/api/intel/device/poll":
			polls++
			if polls < 2 {
				w.Write([]byte(`{"result":"pending"}`))
			} else {
				w.Write([]byte(`{"result":"connected"}`))
			}
		case "/api/intel/status":
			w.Write([]byte(`{"state":"connected","connected":true,"email":"a@b.c","keyLast4":"1234"}`))
		}
	}))
	defer srv.Close()
	code, out, _ := runIntel(t, srv.URL, "login")
	if code != 0 || !strings.Contains(out, "BCDF-GHJK") || !strings.Contains(out, "a@b.c") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	code, out, _ = runIntel(t, srv.URL, "status")
	if code != 0 || !strings.Contains(out, "...1234") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestIntelLoginDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "start") {
			w.Write([]byte(`{"userCode":"X","verificationUri":"u","interval":1}`))
			return
		}
		w.Write([]byte(`{"result":"denied"}`))
	}))
	defer srv.Close()
	if code, _, errs := runIntel(t, srv.URL, "login"); code != 1 || !strings.Contains(errs, "denied") {
		t.Fatalf("code=%d err=%q", code, errs)
	}
}

func TestIntelLogout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method %s", r.Method)
		}
		w.Write([]byte(`{"upstreamRevoked":false}`))
	}))
	defer srv.Close()
	if code, out, _ := runIntel(t, srv.URL, "logout"); code != 0 || !strings.Contains(out, "could not be revoked") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// --- Realistic fake: the real Core intel handlers over a real intellogin.Service
// talking to the fake Bellu Intel server. ---

type cliVault struct {
	mu sync.Mutex
	m  map[string]string
}

func (v *cliVault) Get(_ context.Context, e string) (string, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, ok := v.m[e]
	return s, ok, nil
}
func (v *cliVault) Put(_ context.Context, e, s string) error {
	v.mu.Lock()
	v.m[e] = s
	v.mu.Unlock()
	return nil
}
func (v *cliVault) Delete(_ context.Context, e string) error {
	v.mu.Lock()
	delete(v.m, e)
	v.mu.Unlock()
	return nil
}

type cliFake struct {
	fake     *intellogintest.Server
	srv      *httptest.Server
	password string
	mu       sync.Mutex
	offset   time.Duration
	basic    []string // Authorization headers seen by the Core
}

func (f *cliFake) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC).Add(f.offset)
}

func newCLIFake(t *testing.T, password string) *cliFake {
	t.Helper()
	f := &cliFake{fake: intellogintest.New(), password: password}
	t.Cleanup(f.fake.Close)
	svc, err := intellogin.NewService(intellogin.Options{
		IntelURL: f.fake.URL, Vault: &cliVault{m: map[string]string{}},
		Now: f.now, DeviceName: "test-device",
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db, err := session.Open(context.Background(), filepath.Join(dir, "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	bus := event.New()
	core := httpapi.NewCore(httpapi.Deps{
		Store: session.NewStore(db, bus), Bus: bus, ProjectDir: dir, Home: dir, Version: "test",
		IntelLogin: svc, IntelRedirectBase: "http://127.0.0.1:1",
	})
	az := auth.New(password)
	mux := http.NewServeMux()
	guard := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			f.basic = append(f.basic, r.Header.Get("Authorization"))
			f.mu.Unlock()
			if az.Required() && !az.Authorize(r) {
				http.Error(w, `{"code":"unauthorized","message":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	if err := core.MountCore(mux, guard); err != nil {
		t.Fatal(err)
	}
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

type cliRun struct {
	code      int
	out, errs string
	sleeps    []time.Duration
}

// runFake runs the CLI against f. onSleep (optional) runs before the nth
// (1-based) wait returns; every wait advances the fake's clock by its duration
// so the service's poll interval is honoured.
func runFake(t *testing.T, f *cliFake, password string, onSleep func(n int), args ...string) cliRun {
	t.Helper()
	var r cliRun
	oldSleep := intelSleep
	t.Cleanup(func() { intelSleep = oldSleep })
	intelSleep = func(_ context.Context, d time.Duration) error {
		r.sleeps = append(r.sleeps, d)
		f.mu.Lock()
		f.offset += d
		f.mu.Unlock()
		if onSleep != nil {
			onSleep(len(r.sleeps))
		}
		return nil
	}
	r.code, r.out, r.errs = runIntelProbe(t, f.srv.URL, password, args...)
	return r
}

// runIntelProbe is runIntel with a configurable probe password; intelSleep is
// left to the caller.
func runIntelProbe(t *testing.T, base, password string, args ...string) (int, string, string) {
	t.Helper()
	oldProbe := serverProbe
	t.Cleanup(func() { serverProbe = oldProbe })
	serverProbe = func(cliEnv, string) (string, string, error) { return base, password, nil }
	var out, errb bytes.Buffer
	code := runCLI(append([]string{"intel"}, args...), cliEnv{stdout: &out, stderr: &errb, getenv: func(string) string { return "" }})
	return code, out.String(), errb.String()
}

func noSecrets(t *testing.T, texts ...string) {
	t.Helper()
	for _, s := range texts {
		for _, bad := range []string{"dc_", "device_code", "deviceCode", intellogintest.DefaultKey, "access_token", "refresh_token", "rt_", "at_"} {
			if strings.Contains(s, bad) {
				t.Fatalf("output leaks %q: %q", bad, s)
			}
		}
	}
}

func TestIntelFakeLoginConnected(t *testing.T) {
	f := newCLIFake(t, "")
	r := runFake(t, f, "", func(n int) {
		if n == 2 {
			f.fake.ApproveDevice()
		}
	}, "login")
	if r.code != 0 {
		t.Fatalf("code=%d out=%q err=%q", r.code, r.out, r.errs)
	}
	for _, want := range []string{"ABCD-EFGH", "/device", intellogintest.DefaultEmail} {
		if !strings.Contains(r.out, want) {
			t.Fatalf("missing %q in %q", want, r.out)
		}
	}
	noSecrets(t, r.out, r.errs)
	// Poll respects the returned interval on every wait.
	if len(r.sleeps) < 2 {
		t.Fatalf("sleeps = %v", r.sleeps)
	}
	for _, d := range r.sleeps {
		if d != intellogintest.DeviceInterval*time.Second {
			t.Fatalf("sleeps = %v, want %ds each", r.sleeps, intellogintest.DeviceInterval)
		}
	}

	st := runFake(t, f, "", nil, "status")
	if st.code != 0 || !strings.Contains(st.out, "State: connected") || !strings.Contains(st.out, "Email: "+intellogintest.DefaultEmail) || !strings.Contains(st.out, "Key: ...") {
		t.Fatalf("status: %+v", st)
	}
	noSecrets(t, st.out)
	if strings.Contains(st.out, "bat_") {
		t.Fatalf("full key printed: %q", st.out)
	}
}

func TestIntelFakeLoginDeniedAndExpired(t *testing.T) {
	for name, tc := range map[string]struct {
		act  func(*intellogintest.Server)
		want string
	}{
		"denied":  {(*intellogintest.Server).DenyDevice, "denied"},
		"expired": {(*intellogintest.Server).ExpireDevice, "expired"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCLIFake(t, "")
			r := runFake(t, f, "", func(n int) {
				if n == 1 {
					tc.act(f.fake)
				}
			}, "login")
			if r.code != 1 || !strings.Contains(r.errs, tc.want) || strings.Contains(r.out, "Connected") {
				t.Fatalf("%+v", r)
			}
			st := runFake(t, f, "", nil, "status")
			if !strings.Contains(st.out, "State: disconnected") {
				t.Fatalf("status after %s: %q", name, st.out)
			}
		})
	}
}

func TestIntelFakeStatusDisconnected(t *testing.T) {
	f := newCLIFake(t, "")
	r := runFake(t, f, "", nil, "status")
	if r.code != 0 || !strings.Contains(r.out, "State: disconnected") || strings.Contains(r.out, "Email:") || strings.Contains(r.out, "Key:") {
		t.Fatalf("%+v", r)
	}
}

func TestIntelFakeLogout(t *testing.T) {
	for name, tc := range map[string]struct {
		failRevoke bool
		want       string
	}{
		"revoked":   {false, "was revoked at Bellu Intel"},
		"unrevoked": {true, "could not be revoked"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCLIFake(t, "")
			if r := runFake(t, f, "", func(n int) {
				if n == 1 {
					f.fake.ApproveDevice()
				}
			}, "login"); r.code != 0 {
				t.Fatalf("login: %+v", r)
			}
			if tc.failRevoke {
				f.fake.FailRevoke(500)
			}
			r := runFake(t, f, "", nil, "logout")
			if r.code != 0 || !strings.Contains(r.out, tc.want) {
				t.Fatalf("%+v", r)
			}
			if got := len(f.fake.Revoked()) > 0; got == tc.failRevoke {
				t.Fatalf("upstream revoked = %v, failRevoke = %v", got, tc.failRevoke)
			}
			st := runFake(t, f, "", nil, "status")
			if !strings.Contains(st.out, "State: disconnected") {
				t.Fatalf("status after logout: %q", st.out)
			}
		})
	}
}

func TestIntelFakeBasicAuth(t *testing.T) {
	f := newCLIFake(t, "s3cret")
	r := runFake(t, f, "s3cret", nil, "status")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(auth.Username+":s3cret"))
	if len(f.basic) == 0 || f.basic[0] != want {
		t.Fatalf("Authorization = %v, want %q", f.basic, want)
	}
	// A wrong or missing password surfaces the server's 401 message.
	for _, pw := range []string{"wrong", ""} {
		r := runFake(t, f, pw, nil, "status")
		if r.code != 1 || !strings.Contains(r.errs, "401") || !strings.Contains(r.errs, "unauthorized") {
			t.Fatalf("password %q: %+v", pw, r)
		}
	}
}

func TestIntelFakeIntelDown(t *testing.T) {
	f := newCLIFake(t, "")
	f.fake.FailDevice(500)
	r := runFake(t, f, "", nil, "login")
	if r.code != 1 || !strings.Contains(r.errs, "502") || strings.Contains(r.errs, "server_error") {
		t.Fatalf("%+v", r)
	}
}

func TestIntelServerErrorMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"code":"unavailable","message":"intel login is not configured"}`))
	}))
	defer srv.Close()
	for _, sub := range []string{"login", "status", "logout"} {
		code, _, errs := runIntelProbe(t, srv.URL, "", sub)
		if code != 1 || !strings.Contains(errs, "503") || !strings.Contains(errs, "intel login is not configured") {
			t.Fatalf("%s: code=%d err=%q", sub, code, errs)
		}
	}
}

func TestIntelUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no subcommand":      {},
		"unknown subcommand": {"frobnicate"},
		"extra arg":          {"status", "extra"},
		"unknown flag":       {"status", "--nope"},
	} {
		t.Run(name, func(t *testing.T) {
			code, _, errs := runIntel(t, "http://127.0.0.1:1", args...)
			if code != 2 || !strings.Contains(errs, "bellu intel") && !strings.Contains(errs, "unexpected") && !strings.Contains(errs, "flag") {
				t.Fatalf("code=%d err=%q", code, errs)
			}
		})
	}
}

func TestIntelNoServerAllSubcommands(t *testing.T) {
	for _, sub := range []string{"login", "status", "logout"} {
		code, out, errs := runIntel(t, "", sub)
		if code != 1 || out != "" || !strings.Contains(errs, "bellu serve") {
			t.Fatalf("%s: code=%d out=%q err=%q", sub, code, out, errs)
		}
	}
	// A base URL nobody listens on is also "no server".
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	if code, _, errs := runIntel(t, url, "status"); code != 1 || !strings.Contains(errs, "bellu serve") {
		t.Fatalf("dead server: code=%d err=%q", code, errs)
	}
}

func TestIntelLoginCancelled(t *testing.T) {
	f := newCLIFake(t, "")
	old := intelContext
	t.Cleanup(func() { intelContext = old })

	// Cancelled before the request is sent.
	intelContext = func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return ctx, cancel
	}
	if code, _, errs := runIntelProbe(t, f.srv.URL, "", "login"); code != 1 || !strings.Contains(errs, "cancelled") {
		t.Fatalf("code=%d err=%q", code, errs)
	}

	// Cancelled while waiting between polls.
	ctx, cancel := context.WithCancel(context.Background())
	intelContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	oldSleep := intelSleep
	t.Cleanup(func() { intelSleep = oldSleep })
	intelSleep = func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}
	code, out, errs := runIntelProbe(t, f.srv.URL, "", "login")
	if code != 1 || !strings.Contains(errs, "cancelled") || !strings.Contains(out, "ABCD-EFGH") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestIntelDefaultIntervalAndSleeps(t *testing.T) {
	var polls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/intel/device/start":
			w.Write([]byte(`{"userCode":"BCDF-GHJK","verificationUri":"https://i/device","interval":7}`))
		case "/api/intel/device/poll":
			polls++
			if polls < 3 {
				w.Write([]byte(`{"result":"pending"}`))
				return
			}
			w.Write([]byte(`{"result":"connected"}`))
		default:
			w.Write([]byte(`{"state":"connected","connected":true,"email":"a@b.c"}`))
		}
	}))
	defer srv.Close()
	var got []time.Duration
	oldSleep := intelSleep
	t.Cleanup(func() { intelSleep = oldSleep })
	intelSleep = func(_ context.Context, d time.Duration) error { got = append(got, d); return nil }
	code, out, _ := runIntelProbe(t, srv.URL, "", "login")
	if code != 0 || !strings.Contains(out, "a@b.c") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if len(got) != 3 || got[0] != 7*time.Second || got[1] != 7*time.Second || got[2] != 7*time.Second {
		t.Fatalf("sleeps = %v", got)
	}
}
