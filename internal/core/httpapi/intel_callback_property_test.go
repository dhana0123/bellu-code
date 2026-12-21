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

type p9Vault struct {
	mu sync.Mutex
	m  map[string]string
}

func (v *p9Vault) Get(_ context.Context, e string) (string, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, ok := v.m[e]
	return s, ok, nil
}
func (v *p9Vault) Put(_ context.Context, e, s string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.m[e] = s
	return nil
}
func (v *p9Vault) Delete(_ context.Context, e string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.m, e)
	return nil
}

type p9Clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *p9Clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *p9Clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type p9Resp struct {
	status int
	body   string
	csp    string
}

func p9Call(h Handler, q url.Values) p9Resp {
	r := httptest.NewRequest(http.MethodGet, "/api/intel/callback?"+q.Encode(), nil)
	w := httptest.NewRecorder()
	if err := h(w, r); err != nil {
		return p9Resp{status: -1, body: err.Error()}
	}
	res := w.Result()
	return p9Resp{res.StatusCode, w.Body.String(), res.Header.Get("Content-Security-Policy")}
}

// p9Authorize follows Intel's authorize redirect and returns the state and
// code Intel hands back to the callback.
func p9Authorize(t *rapid.T, u string) (state, code string) {
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := resp.Location()
	if err != nil {
		t.Fatal(err)
	}
	return loc.Query().Get("state"), loc.Query().Get("code")
}

// Feature: bellu-intel-login, Property 9: Failures do not leak detail
// **Validates: Requirements 10.6**
func TestP9CallbackFailuresDoNotLeakDetail(t *testing.T) {
	want := p9Resp{
		status: http.StatusBadRequest,
		body:   "<!doctype html><meta charset=\"utf-8\"><title>Bellu Intel</title><p>" + intelPageFailed + "</p>\n",
		csp:    "default-src 'none'; style-src 'none'",
	}
	rapid.Check(t, func(rt *rapid.T) {
		kind := rapid.SampledFrom([]string{"unknown", "expired", "replayed", "tokenError", "unreachable", "intelError", "noCode"}).Draw(rt, "kind")
		tok := rapid.StringMatching(`[A-Za-z0-9_-]{12,40}`)
		fake := intellogintest.New()
		defer fake.Close()
		clk := &p9Clock{t: time.Unix(1700000000, 0)}
		svc, err := intellogin.NewService(intellogin.Options{
			IntelURL:   fake.URL,
			HTTPClient: &http.Client{Timeout: 200 * time.Millisecond},
			Vault:      &p9Vault{m: map[string]string{}},
			Now:        clk.now,
			DeviceName: "Bellu Code on test",
		})
		if err != nil {
			rt.Fatal(err)
		}
		h := NewCore(Deps{IntelLogin: svc}).Handlers()["intel.callback"]

		q := url.Values{}
		var secrets []string
		start := func() (string, string) {
			u, err := svc.Start("http://127.0.0.1:4096")
			if err != nil {
				rt.Fatal(err)
			}
			return p9Authorize(rt, u)
		}
		switch kind {
		case "unknown":
			q.Set("state", tok.Draw(rt, "state"))
			q.Set("code", tok.Draw(rt, "code"))
		case "expired":
			s, c := start()
			clk.add(24 * time.Hour)
			q.Set("state", s)
			q.Set("code", c)
		case "replayed":
			s, c := start()
			if r := p9Call(h, url.Values{"state": {s}, "code": {c}}); r.status != http.StatusOK {
				rt.Fatalf("setup: first callback %+v", r)
			}
			q.Set("state", s)
			q.Set("code", c)
		case "tokenError":
			fake.FailToken(rapid.SampledFrom([]int{400, 401, 403, 429, 500, 502, 503}).Draw(rt, "status"))
			s, c := start()
			q.Set("state", s)
			q.Set("code", c)
		case "unreachable":
			s, c := start()
			fake.Close()
			q.Set("state", s)
			q.Set("code", c)
		case "intelError":
			s, _ := start()
			q.Set("state", s)
			q.Set("error", rapid.SampledFrom([]string{"access_denied", "server_error", "invalid_request", "temporarily_unavailable"}).Draw(rt, "error"))
			desc := tok.Draw(rt, "description")
			q.Set("error_description", desc)
			secrets = append(secrets, desc)
		case "noCode":
			s, _ := start()
			q.Set("state", s)
		}
		secrets = append(secrets, q.Get("state"), q.Get("code"))

		got := p9Call(h, q)
		if got != want {
			rt.Fatalf("%s: response differs from the fixed failure page: %+v", kind, got)
		}
		for _, s := range secrets {
			if s != "" && strings.Contains(got.body+got.csp, s) {
				rt.Fatalf("%s: response contains %q", kind, s)
			}
		}
		if strings.Contains(strings.ToLower(got.body), "<script") {
			rt.Fatalf("%s: failure page has a script", kind)
		}
	})
}
