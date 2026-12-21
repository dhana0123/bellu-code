package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/intellogin"
	"github.com/dhana0123/bellu-code/internal/intellogin/intellogintest"
)

type p13Vault struct {
	mu sync.Mutex
	m  map[string]string
}

func (v *p13Vault) Get(_ context.Context, e string) (string, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, ok := v.m[e]
	return s, ok, nil
}
func (v *p13Vault) Put(_ context.Context, e, s string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.m[e] = s
	return nil
}
func (v *p13Vault) Delete(_ context.Context, e string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.m, e)
	return nil
}

type p13Clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *p13Clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *p13Clock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// p13Secret draws a credential-like value that cannot match ordinary text.
func p13Secret(label string) *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		return "zq" + label + "-" + rapid.StringMatching(`[A-Za-z0-9]{20,40}`).Draw(t, label)
	})
}

// Feature: bellu-intel-login, Property 13: Secrets never leave the server
//
// **Validates: Requirements 11.1, 12.2**
func TestProperty13SecretsNeverLeaveTheServer(t *testing.T) {
	logs := secretCaptureLogs(t)
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		key := p13Secret("bskg").Draw(rt, "key")
		fake := intellogintest.New()
		defer fake.Close()
		fake.SetKey(key)
		fake.SetAccount("zqmail"+key[len(key)-6:]+"@example.com", "Zq User")
		clk := &p13Clock{t: time.Unix(1700000000, 0)}
		vault := &p13Vault{m: map[string]string{}}
		svc, err := intellogin.NewService(intellogin.Options{
			IntelURL: fake.URL, Vault: vault,
			Now: clk.now, DeviceName: "p13",
		})
		if err != nil {
			rt.Fatal(err)
		}
		e.core.d.IntelLogin = svc
		e.core.d.IntelRedirectBase = "http://127.0.0.1:4096"

		type surface struct{ name, text string }
		var surfaces []surface
		take := func(name string, rec *httptest.ResponseRecorder) *httptest.ResponseRecorder {
			var b strings.Builder
			b.WriteString(rec.Body.String())
			b.WriteString(" status=" + http.StatusText(rec.Code))
			for k, v := range rec.Header() {
				b.WriteString(" " + k + ": " + strings.Join(v, ","))
			}
			surfaces = append(surfaces, surface{name, b.String()})
			return rec
		}
		call := func(name, method, path string) *httptest.ResponseRecorder {
			return take(name, e.do(method, path, ""))
		}
		popup := func() {
			rec := call("connect.start", "POST", "/api/intel/connect/start")
			if rec.Code != 200 {
				rt.Fatalf("connect.start: %d %s", rec.Code, rec.Body)
			}
			u := decode[IntelConnectStart](t, rec).URL
			c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			resp, err := c.Get(u)
			if err != nil {
				rt.Fatal(err)
			}
			resp.Body.Close()
			loc, err := url.Parse(resp.Header.Get("Location"))
			if err != nil {
				rt.Fatal(err)
			}
			state, code := loc.Query().Get("state"), loc.Query().Get("code")
			// A bad callback with a real code but an unknown state, then the good one.
			call("callback.badstate", "GET", "/api/intel/callback?state=nope&code="+url.QueryEscape(code))
			call("callback.nocode", "GET", "/api/intel/callback?state="+url.QueryEscape(state)+"&code=")
			rec = call("callback", "GET", "/api/intel/callback?state="+url.QueryEscape(state)+"&code="+url.QueryEscape(code))
			if rec.Code != 200 && rec.Code != 400 {
				rt.Fatalf("callback: %d", rec.Code)
			}
		}
		device := func() {
			if call("device.start", "POST", "/api/intel/device/start").Code != 200 {
				rt.Fatal("device.start failed")
			}
			clk.advance(time.Minute)
			call("device.poll.pending", "POST", "/api/intel/device/poll")
			switch rapid.IntRange(0, 2).Draw(rt, "deviceOutcome") {
			case 0:
				fake.ApproveDevice()
			case 1:
				fake.DenyDevice()
			default:
				fake.FailToken(500)
			}
			clk.advance(time.Minute)
			call("device.poll", "POST", "/api/intel/device/poll")
			fake.FailToken(0)
		}

		if rapid.Bool().Draw(rt, "failTokenOnCallback") {
			fake.FailToken(500)
		}
		popup()
		fake.FailToken(0)
		device()
		call("status", "GET", "/api/intel/status")
		clk.advance(24 * time.Hour) // forces a re-verify with a refresh grant
		call("status.later", "GET", "/api/intel/status")
		if rapid.Bool().Draw(rt, "failRevoke") {
			fake.FailRevoke(500)
		}
		call("disconnect", "DELETE", "/api/intel/connection")
		call("status.after", "GET", "/api/intel/status")

		// The secrets: the key, every code, device code and token the fake saw.
		secrets := []string{key}
		for _, r := range fake.Requests() {
			for _, k := range []string{"code", "device_code", "refresh_token", "token", "code_verifier"} {
				if v := r.Form.Get(k); len(v) >= 8 {
					secrets = append(secrets, v)
				}
			}
		}
		for _, tok := range fake.Revoked() {
			secrets = append(secrets, tok)
		}
		vault.mu.Lock()
		if v := vault.m[intellogin.EntryRefreshToken]; v != "" {
			secrets = append(secrets, v)
		}
		vault.mu.Unlock()

		if fake.Count("/oauth/token") < 2 || len(secrets) < 3 {
			rt.Fatalf("flows did not reach Intel: %d token requests, %d secrets", fake.Count("/oauth/token"), len(secrets))
		}
		for _, s := range surfaces {
			if leaks := secretLeaks(s.text, secrets...); len(leaks) > 0 {
				rt.Fatalf("secret leaked in %s: %v", s.name, leaks)
			}
		}
		if leaks := secretLeaks(logs.String(), secrets...); len(leaks) > 0 {
			rt.Fatalf("secret leaked in log: %v", leaks)
		}
	})
}
