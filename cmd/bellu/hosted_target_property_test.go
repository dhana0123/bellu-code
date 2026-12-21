package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"

	coreconfig "github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/intellogin"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

const legacyHost = "graph.belluai.com"

func hostIsLegacy(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && strings.EqualFold(u.Hostname(), legacyHost)
}

var (
	genIntelURL = rapid.Custom(func(t *rapid.T) string {
		host := rapid.SampledFrom([]string{"intel.belluai.com", "intel.example.org", "a-b.example.net", "10.1.2.3"}).Draw(t, "host")
		s := "https://" + host
		if rapid.Bool().Draw(t, "port") {
			s += ":" + rapid.SampledFrom([]string{"443", "8443", "9000"}).Draw(t, "p")
		}
		if rapid.Bool().Draw(t, "path") {
			s += "/" + rapid.SampledFrom([]string{"v1", "api/intel", "x"}).Draw(t, "seg")
		}
		return s + strings.Repeat("/", rapid.IntRange(0, 3).Draw(t, "slashes"))
	})
	genToken = rapid.StringMatching(`[A-Za-z0-9._~+-]{8,64}`)
	// Legacy values a stale config may still hold, in several spellings.
	genLegacy = rapid.SampledFrom([]string{"", legacyHostedGraphURL, legacyHostedGraphURL + "/", "https://example.com"})
)

type connectedStatus struct{}

func (connectedStatus) Status(context.Context) (intellogin.Status, error) {
	return intellogin.Status{Connected: true}, nil
}

// connectedBridge builds a bridge over a fresh store, holding token when it is
// not empty.
func connectedBridge(t *testing.T, rt *rapid.T, intelURL, token string) *intelBridge {
	creds := credential.Open(t.TempDir())
	b, err := newIntelBridge(creds, intelURL)
	if err != nil {
		rt.Fatal(err)
	}
	if token != "" {
		if err := (intelVault{creds}).Put(context.Background(), intellogin.EntryAccessToken, token); err != nil {
			rt.Fatal(err)
		}
	}
	return b
}

// Feature: intel-graph-gateway, Property 10: Hosted plan target
// **Validates: Requirements 6.2, 6.3, 6.4**
func TestPropertyHostedTarget(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		intelURL := genIntelURL.Draw(rt, "intel")
		token := genToken.Draw(rt, "token")
		creds := credential.Open(t.TempDir())
		b, err := newIntelBridge(creds, intelURL)
		if err != nil {
			rt.Fatal(err)
		}

		// Disconnected: nothing to target.
		if u, k := b.hostedTarget(); u != "" || k != "" {
			rt.Fatalf("disconnected target %q %q", u, k)
		}
		var nilB *intelBridge
		if u, k := nilB.hostedTarget(); u != "" || k != "" {
			rt.Fatal("nil bridge has a target")
		}

		if err := (intelVault{creds}).Put(context.Background(), intellogin.EntryAccessToken, token); err != nil {
			rt.Fatal(err)
		}
		want := strings.TrimRight(intelURL, "/") + "/graph"
		u, k := b.hostedTarget()
		if u != want || k != token || strings.Contains(strings.TrimPrefix(u, "https://"), "//") || hostIsLegacy(u) {
			rt.Fatalf("target %q %q, want %q %q", u, k, want, token)
		}

		// The Resolver's hosted plan reads the same target, whatever the
		// config holds for cve/bskg URLs.
		legacy := genLegacy.Draw(rt, "legacy")
		cfg := coreconfig.Config{BSKG: &coreconfig.BSKG{URL: legacy}}
		res := newVulnResolver(vulnResolverDeps{
			Intel:     connectedStatus{},
			Current:   func() coreconfig.Config { return cfg },
			HostedURL: func() string { u, _ := b.hostedTarget(); return u },
			HostedKey: func() string { _, k := b.hostedTarget(); return k },
		})
		pl, err := res.Plan(context.Background())
		if err != nil || pl.Kind != vulnsource.KindHosted || pl.Engine == nil {
			rt.Fatalf("plan %+v %v", pl, err)
		}
		if pl.Engine.BSKGURL != want || pl.Engine.Key() != token || hostIsLegacy(pl.Engine.BSKGURL) {
			rt.Fatalf("plan target %q", pl.Engine.BSKGURL)
		}

		// The cache collector uses the same target unless an own key is set,
		// and never the legacy address.
		w := &bskgWiring{cfg: func() coreconfig.Config { return cfg }, hosted: b.hostedTarget}
		if c := w.resolve(); c.URL != want || string(c.Key) != token || hostIsLegacy(c.URL) {
			rt.Fatalf("cache target %q", c.URL)
		}

		// Disconnected again: the plan keeps no hosted target and the
		// collector is unconfigured, with the legacy URL dropped.
		if err := (intelVault{creds}).Delete(context.Background(), intellogin.EntryAccessToken); err != nil {
			rt.Fatal(err)
		}
		if u, k := b.hostedTarget(); u != "" || k != "" {
			rt.Fatalf("after disconnect %q %q", u, k)
		}
		if c := w.resolve(); c.URL != "" || c.Key != "" || hostIsLegacy(c.URL) {
			rt.Fatalf("cache after disconnect %+v", c)
		}
	})
}

// For any configuration, including defaults and the old default left in
// bskg.url, the collector never targets graph.belluai.com.
func TestPropertyHostedNeverLegacyHost(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		legacy := genLegacy.Draw(rt, "legacy")
		var cfg coreconfig.Config
		switch rapid.IntRange(0, 2).Draw(rt, "shape") {
		case 0: // zero config: no BSKG block
		case 1:
			cfg = coreconfig.Default()
		default:
			cfg.BSKG = &coreconfig.BSKG{URL: legacy}
			if rapid.Bool().Draw(rt, "ownkey") {
				cfg.BSKG.APIKey = "own-key"
			}
		}
		var hosted func() (string, string)
		if rapid.Bool().Draw(rt, "connected") {
			b := connectedBridge(t, rt, genIntelURL.Draw(rt, "intel"), genToken.Draw(rt, "token"))
			hosted = b.hostedTarget
		}
		w := &bskgWiring{cfg: func() coreconfig.Config { return cfg }, hosted: hosted}
		c := w.resolve()
		if hostIsLegacy(c.URL) {
			rt.Fatalf("collector targets legacy host: %q", c.URL)
		}
		if c.Key == "" && c.URL != "" {
			rt.Fatalf("keyless collector keeps URL %q", c.URL)
		}
		// Default config leaves the own-graph key empty, so the legacy value
		// is only reachable here with a key the user typed.
		if cfg.BSKG != nil && cfg.BSKG.APIKey == "" && hosted == nil && (c.URL != "" || c.Key != "") {
			rt.Fatalf("unconfigured collector %+v", c)
		}
	})
}

// The hosted CVE client sends its requests to <intel.url>/graph with the
// Intel token, and to no other host.
func TestPropertyHostedClientTargetsIntel(t *testing.T) {
	var mu sync.Mutex
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	rapid.Check(t, func(rt *rapid.T) {
		prefix := rapid.SampledFrom([]string{"", "/v1", "/api/intel"}).Draw(rt, "prefix")
		intelURL := srv.URL + prefix + strings.Repeat("/", rapid.IntRange(0, 3).Draw(rt, "slashes"))
		token := genToken.Draw(rt, "token")
		b := connectedBridge(t, rt, intelURL, token)

		mu.Lock()
		gotPath, gotAuth = "", ""
		mu.Unlock()
		_, _ = b.hostedClient(0).Vulnerability(context.Background(), "CVE-2024-0001")
		mu.Lock()
		defer mu.Unlock()
		if want := prefix + "/graph/v1/vulnerabilities/CVE-2024-0001"; gotPath != want {
			rt.Fatalf("path %q, want %q", gotPath, want)
		}
		if gotAuth != "Bearer "+token {
			rt.Fatalf("auth %q", gotAuth)
		}

		// Disconnected: the client sends nothing.
		d := connectedBridge(t, rt, intelURL, "")
		gotPath = ""
		_, _ = d.hostedClient(0).Vulnerability(context.Background(), "CVE-2024-0001")
		if gotPath != "" {
			rt.Fatalf("disconnected client sent %q", gotPath)
		}
	})
}
