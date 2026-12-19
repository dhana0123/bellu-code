package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
)

// fakeAuth is an OAuth authorization server plus a protected MCP endpoint.
type fakeAuth struct {
	srv *httptest.Server
	mu  sync.Mutex
	// settings
	access, refresh string
	failToken       bool
	echoSecrets     bool // failing token responses echo the request form
	// observations
	verifiers  []string
	codes      []string
	refreshes  int
	bearerSeen []string
}

func newFakeAuth(t testing.TB) *fakeAuth {
	f := &fakeAuth{access: "acc-1", refresh: "ref-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": f.srv.URL + "/auth", "token_endpoint": f.srv.URL + "/tok",
			"registration_endpoint": f.srv.URL + "/reg"})
	})
	mux.HandleFunc("/reg", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"client_id":"cid"}`))
	})
	mux.HandleFunc("/tok", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.failToken {
			w.WriteHeader(http.StatusBadRequest)
			if f.echoSecrets {
				_, _ = w.Write([]byte(r.Form.Encode()))
			}
			return
		}
		if r.Form.Get("grant_type") == "refresh_token" {
			f.refreshes++
		} else {
			f.verifiers = append(f.verifiers, r.Form.Get("code_verifier"))
			f.codes = append(f.codes, r.Form.Get("code"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": f.access, "refresh_token": f.refresh, "expires_in": 3600})
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.bearerSeen = append(f.bearerSeen, r.Header.Get("Authorization"))
		f.mu.Unlock()
		http.Error(w, "no", http.StatusUnauthorized)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func newOAuth(t testing.TB, f *fakeAuth) (*OAuth, *time.Time) {
	now := time.Unix(1_700_000_000, 0)
	return &OAuth{Store: credential.Open(t.TempDir()), HTTP: f.srv.Client(), Now: func() time.Time { return now },
		Redirect: "http://localhost/cb"}, &now
}

func stateOf(t testing.TB, authURL string) string {
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("state")
}

// Feature: skills-mcp-context-composer-parity, Property 16: The PKCE challenge is always derived from its own verifier
func TestPropertyPKCEChallenge(t *testing.T) {
	f := newFakeAuth(t)
	rapid.Check(t, func(rt *rapid.T) {
		o, _ := newOAuth(t, f)
		name := rapid.StringMatching(`[a-z]{1,8}`).Draw(rt, "name")
		authURL, err := o.Start(name, f.srv.URL+"/mcp")
		if err != nil {
			rt.Fatal(err)
		}
		u, _ := url.Parse(authURL)
		q := u.Query()
		o.mu.Lock()
		p := o.pending[q.Get("state")]
		o.mu.Unlock()
		if n := len(p.verifier); n < 43 || n > 128 {
			rt.Fatalf("verifier length %d", n)
		}
		if q.Get("code_challenge") != challengeS256(p.verifier) || q.Get("code_challenge_method") != "S256" {
			rt.Fatalf("challenge mismatch")
		}
		if strings.Contains(authURL, p.verifier) {
			rt.Fatalf("verifier in URL")
		}
	})
}

func TestChallengeS256Vector(t *testing.T) { // RFC 7636 appendix B
	got := challengeS256("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatal(got)
	}
}

// Feature: skills-mcp-context-composer-parity, Property 17: Only a known, unexpired state is exchanged
func TestPropertyStateConsumption(t *testing.T) {
	f := newFakeAuth(t)
	rapid.Check(t, func(rt *rapid.T) {
		o, now := newOAuth(t, f)
		authURL, err := o.Start("srv", f.srv.URL+"/mcp")
		if err != nil {
			rt.Fatal(err)
		}
		state := stateOf(t, authURL)
		kind := rapid.IntRange(0, 2).Draw(rt, "kind")
		age := time.Duration(rapid.IntRange(0, 20*60).Draw(rt, "age")) * time.Second
		*now = now.Add(age)
		use := state
		if kind == 0 {
			use = state + rapid.StringMatching(`[a-z]{1,5}`).Draw(rt, "junk")
		}
		before := len(f.codes)
		name, err := o.Callback(context.Background(), use, "code-x")
		valid := kind != 0 && age <= pendingLifetime
		_, stored, _ := o.Store.Get("mcp:srv")
		if valid {
			if err != nil || name != "srv" || !stored {
				rt.Fatalf("valid callback failed: %v %v", err, stored)
			}
			// second use fails and exchanges nothing
			before = len(f.codes)
			if _, err := o.Callback(context.Background(), use, "code-x"); err != ErrUnknownState || len(f.codes) != before {
				rt.Fatalf("state reused: %v", err)
			}
			return
		}
		if err != ErrUnknownState || stored || len(f.codes) != before {
			rt.Fatalf("invalid callback accepted: %v stored=%v", err, stored)
		}
	})
}

// Feature: skills-mcp-context-composer-parity, Property 18: OAuth secrets never appear in observable output
func TestPropertySecretsNotObservable(t *testing.T) {
	f := newFakeAuth(t)
	rapid.Check(t, func(rt *rapid.T) {
		sec := func(label string) string { return label + rapid.StringMatching(`[A-Za-z0-9]{12,24}`).Draw(rt, label) }
		access, refresh, code := sec("acc"), sec("ref"), sec("code")
		f.mu.Lock()
		f.access, f.refresh, f.failToken, f.echoSecrets = access, refresh, false, true
		f.verifiers, f.codes = nil, nil
		f.mu.Unlock()
		o, now := newOAuth(t, f)
		var observed []string
		authURL, err := o.Start("srv", f.srv.URL+"/mcp")
		if err != nil {
			rt.Fatal(err)
		}
		observed = append(observed, authURL)
		state := stateOf(t, authURL)
		// failing exchange (server echoes the form back)
		f.mu.Lock()
		f.failToken = true
		f.mu.Unlock()
		_, err = o.Callback(context.Background(), state, code)
		if err == nil {
			rt.Fatal("expected failure")
		}
		observed = append(observed, err.Error())
		// successful flow, then failing refresh
		f.mu.Lock()
		f.failToken = false
		f.mu.Unlock()
		authURL, _ = o.Start("srv", f.srv.URL+"/mcp")
		if _, err := o.Callback(context.Background(), stateOf(t, authURL), code); err != nil {
			rt.Fatal(err)
		}
		f.mu.Lock()
		verifier := f.verifiers[len(f.verifiers)-1]
		f.failToken = true
		f.mu.Unlock()
		*now = now.Add(2 * time.Hour)
		_, _, err = o.Token(context.Background(), "srv")
		if err == nil {
			rt.Fatal("expected refresh failure")
		}
		observed = append(observed, err.Error(), "unknown:"+errString(o.Callback(context.Background(), "nope", code)))
		// manager status and its JSON
		m := New(Options{OAuth: o})
		defer m.Close()
		m.Apply(map[string]config.MCPServer{"srv": {Type: "remote", URL: f.srv.URL + "/mcp"}})
		m.Wait()
		for _, s := range m.Statuses() {
			b, _ := json.Marshal(s)
			observed = append(observed, string(b))
		}
		for _, text := range observed {
			for _, secret := range []string{access, refresh, code, verifier} {
				if strings.Contains(text, secret) {
					rt.Fatalf("secret leaked in %q", text)
				}
			}
		}
	})
}

func errString(_ string, err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestTokenRefreshesBeforeConnect(t *testing.T) {
	f := newFakeAuth(t)
	o, now := newOAuth(t, f)
	authURL, err := o.Start("srv", f.srv.URL+"/mcp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Callback(context.Background(), stateOf(t, authURL), "c"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(2 * time.Hour) // expired
	f.mu.Lock()
	f.access = "acc-2"
	f.mu.Unlock()
	m := New(Options{OAuth: o})
	defer m.Close()
	m.Apply(map[string]config.MCPServer{"srv": {Type: "remote", URL: f.srv.URL + "/mcp"}})
	m.Wait()
	f.mu.Lock()
	seen, refreshes := append([]string(nil), f.bearerSeen...), f.refreshes
	f.mu.Unlock()
	if refreshes != 1 || len(seen) == 0 || seen[0] != "Bearer acc-2" {
		t.Fatalf("refreshes=%d bearer=%v", refreshes, seen)
	}
	c, _, _ := o.Store.Get("mcp:srv")
	if c.Access.Reveal() != "acc-2" || c.Expires <= now.UnixMilli() {
		t.Fatalf("new tokens not stored: %+v", c.Expires)
	}
}

func TestRefreshFailureSetsAuthRequired(t *testing.T) {
	f := newFakeAuth(t)
	o, now := newOAuth(t, f)
	authURL, _ := o.Start("srv", f.srv.URL+"/mcp")
	if _, err := o.Callback(context.Background(), stateOf(t, authURL), "c"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.failToken = true
	f.mu.Unlock()
	*now = now.Add(2 * time.Hour)
	m := New(Options{OAuth: o})
	defer m.Close()
	m.Apply(map[string]config.MCPServer{"srv": {Type: "remote", URL: f.srv.URL + "/mcp"}})
	m.Wait()
	st := status(t, m, "srv")
	if st.Status != StateFailed || st.Auth != AuthRequired || st.Error == "" {
		t.Fatalf("status %+v", st)
	}
}

func TestRemoveDeletesRecord(t *testing.T) {
	f := newFakeAuth(t)
	o, _ := newOAuth(t, f)
	authURL, _ := o.Start("srv", f.srv.URL+"/mcp")
	if _, err := o.Callback(context.Background(), stateOf(t, authURL), "c"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := o.Token(context.Background(), "srv"); !ok {
		t.Fatal("record missing")
	}
	if err := o.Remove("srv"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := o.Token(context.Background(), "srv"); ok || err != nil {
		t.Fatalf("record still present: %v %v", ok, err)
	}
}

func TestStartFallsBackWithoutMetadata(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	o := &OAuth{Store: credential.Open(t.TempDir()), HTTP: srv.Client(), Redirect: "http://localhost/cb"}
	authURL, err := o.Start("s", srv.URL+"/mcp")
	if err != nil || !strings.HasPrefix(authURL, srv.URL+"/authorize?") {
		t.Fatalf("%q %v", authURL, err)
	}
}
