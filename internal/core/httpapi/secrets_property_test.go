package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/bskg"
	"github.com/dhana0123/bellu-code/internal/bskgcache"
	"github.com/dhana0123/bellu-code/internal/bskgschema"
	"github.com/dhana0123/bellu-code/internal/graph"
	"github.com/dhana0123/bellu-code/internal/graph/batch"
)

// secretValue draws a credential-like value. The fixed prefix and the random
// tail make an accidental match with ordinary text impossible.
func secretValue(label string) *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		return "zq" + label + "-" + rapid.StringMatching(`[A-Za-z0-9]{20,40}`).Draw(t, label)
	})
}

// secretLeaks lists the secrets that appear in surface.
func secretLeaks(surface string, secrets ...string) []string {
	var out []string
	for _, s := range secrets {
		if s != "" && strings.Contains(surface, s) {
			out = append(out, s)
		}
	}
	return out
}

// secretCaptureLogs routes the default logger into a buffer until the test ends.
type secretLogBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *secretLogBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *secretLogBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func secretCaptureLogs(t *testing.T) *secretLogBuf {
	t.Helper()
	buf := &secretLogBuf{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

// Feature: bellu-code-clean-rebuild, Property 25: Secrets never leak (provider credentials)
//
// **Validates: Requirements 7.7**
func TestSecretsProperty_ProviderCredentialNeverLeaks(t *testing.T) {
	logs := secretCaptureLogs(t)
	prevWait := ConfigReloadWait
	ConfigReloadWait = 50 * time.Millisecond // the watcher is not running here; reload by hand
	t.Cleanup(func() { ConfigReloadWait = prevWait })
	e := newEnv(t) // one server for all cases: each case overwrites the credential and config
	rapid.Check(t, func(rt *rapid.T) {
		key := secretValue("key").Draw(rt, "key")
		access := secretValue("access").Draw(rt, "access")
		refresh := secretValue("refresh").Draw(rt, "refresh")
		optSecret := secretValue("opt").Draw(rt, "optSecret")
		header := secretValue("hdr").Draw(rt, "header")
		secrets := []string{key, access, refresh, optSecret, header}

		var surfaces []string
		take := func(name string, rec *httptest.ResponseRecorder) {
			surfaces = append(surfaces, name+" "+rec.Body.String())
			for k, v := range rec.Header() {
				surfaces = append(surfaces, name+" header "+k+": "+strings.Join(v, ","))
			}
		}

		// Store a key credential, or an oauth credential, for the fake provider.
		var body string
		if rapid.Bool().Draw(rt, "oauth") {
			body = fmt.Sprintf(`{"type":"oauth","access":%q,"refresh":%q,"expires":1}`, access, refresh)
		} else {
			body = fmt.Sprintf(`{"key":%q}`, key)
		}
		rec := e.do("PUT", "/api/credential/fake", body)
		if rec.Code != 204 {
			rt.Fatalf("set credential: %d %s", rec.Code, rec.Body)
		}
		take("credential.set", rec)
		// Rejected requests must not echo the value either.
		take("credential.unknown", e.do("PUT", "/api/credential/no-such-provider", fmt.Sprintf(`{"key":%q}`, key)))
		take("credential.badtype", e.do("PUT", "/api/credential/fake", fmt.Sprintf(`{"type":"nope","key":%q,"access":%q}`, key, access)))
		take("credential.badbody", e.do("PUT", "/api/credential/fake", fmt.Sprintf(`{"key":%q,"extra":%q`, key, refresh)))
		// Put the credential back in case the bad-type request replaced it.
		if rec = e.do("PUT", "/api/credential/fake", body); rec.Code != 204 {
			rt.Fatalf("set credential again: %d %s", rec.Code, rec.Body)
		}

		// Config carries a secret-looking option and a header.
		patch := fmt.Sprintf(`{"providers":{"fake":{"options":{"api_key":%q},"headers":{"X-Auth":%q}}}}`, optSecret, header)
		rec = e.do("PATCH", "/api/config", patch)
		if rec.Code != 200 {
			rt.Fatalf("patch config: %d %s", rec.Code, rec.Body)
		}
		take("config.update", rec)
		take("config.get", e.do("GET", "/api/config", ""))
		take("provider.list", e.do("GET", "/api/provider", ""))
		take("model.list", e.do("GET", "/api/model", ""))

		// A turn runs while the credential is in use.
		s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
		rec = e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"hi","model":{"provider_id":"fake","model_id":"m"}}`)
		if rec.Code != 202 {
			rt.Fatalf("prompt: %d %s", rec.Code, rec.Body)
		}
		take("prompt", rec)
		rn, _ := e.core.existingRunner(s.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := rn.Wait(ctx); err != nil {
			rt.Fatal(err)
		}
		take("message.list", e.do("GET", "/api/session/"+s.ID+"/message", ""))
		take("session.get", e.do("GET", "/api/session/"+s.ID, ""))

		// Event_Stream messages.
		for _, ev := range e.bus.Snapshot() {
			surfaces = append(surfaces, "event "+ev.Type+" "+string(ev.Data))
		}
		surfaces = append(surfaces, "log "+logs.String())

		// The stored credential is the one place the value lives, and the
		// provider list reports only a flag.
		if got := decode[DataList[ProviderEntry]](t, e.do("GET", "/api/provider", "")); !hasCredentialFor(got.Data, "fake") {
			rt.Fatalf("has_credentials is false for fake")
		}
		for _, surface := range surfaces {
			if leaks := secretLeaks(surface, secrets...); len(leaks) > 0 {
				name, _, _ := strings.Cut(surface, " ")
				rt.Fatalf("secret leaked in %s: %v", name, leaks)
			}
		}
	})
}

func hasCredentialFor(list []ProviderEntry, id string) bool {
	for _, p := range list {
		if p.ID == id {
			return p.HasCredentials
		}
	}
	return false
}

// secretFailingLooker fails with an error that repeats the key, as a transport
// error or a server body can.
type secretFailingLooker struct{ key string }

func (l secretFailingLooker) AffectedPackages(context.Context, string) (bskg.Result, error) {
	return bskg.Result{}, fmt.Errorf("dial tcp 10.0.0.1:443: Authorization: Bearer %s refused", l.key)
}

// secretRecorder is a BSKG test server that records every request.
type secretRecorder struct {
	mu       sync.Mutex
	requests []string // method, URL, headers and body, one string per request
	auths    []string
	fail     int // status to answer with; 0 means a normal answer
	redirect string
}

func (s *secretRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	buf := new(bytes.Buffer)
	_, _ = buf.ReadFrom(r.Body)
	hdr := r.Header.Clone()
	hdr.Del("Authorization")
	s.mu.Lock()
	s.requests = append(s.requests, r.Method+" "+r.URL.String()+" "+fmt.Sprint(hdr)+" "+buf.String())
	s.auths = append(s.auths, r.Header.Get("Authorization"))
	fail, redirect := s.fail, s.redirect
	s.mu.Unlock()
	if redirect != "" {
		http.Redirect(w, r, redirect, http.StatusFound)
		return
	}
	if fail != 0 {
		// Servers sometimes echo what they were sent.
		http.Error(w, "rejected "+r.Header.Get("Authorization"), fail)
		return
	}
	fmt.Fprint(w, `{"vulnerabilities":[{"cveID":"CVE-2021-23337","severity":"HIGH","description":"template injection"},`+
		`{"id":"GHSA-xxxx-yyyy-zzzz","severity":"low","summary":"advisory"}]}`)
}

func (s *secretRecorder) snapshot() (reqs, auths []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...), append([]string(nil), s.auths...)
}

// secretGraphDump returns every entity of the cache kinds as JSON text.
func secretGraphDump(t *rapid.T, e graph.Engine) string {
	var sb strings.Builder
	for _, kind := range []string{"package", "dependency", "cve", "advisory", bskgschema.KindLookup} {
		var cursor string
		for {
			pg, err := e.Query().Find(context.Background(), graph.FindQuery{Type: kind, Paging: graph.Paging{PageSize: graph.MaxPageSize, Cursor: cursor}})
			if err != nil {
				t.Fatalf("find %s: %v", kind, err)
			}
			b, err := json.Marshal(pg.Items)
			if err != nil {
				t.Fatalf("marshal %s: %v", kind, err)
			}
			sb.Write(b)
			if pg.NextCursor == "" {
				break
			}
			cursor = pg.NextCursor
		}
	}
	return sb.String()
}

// Feature: bellu-code-clean-rebuild, Property 25: Secrets never leak (BSKG key)
//
// **Validates: Requirements 7.7, 15.9**
func TestSecretsProperty_BSKGKeyNeverLeaks(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		key := secretValue("bskg").Draw(rt, "key")
		mode := rapid.SampledFrom([]string{"ok", "http_error", "transport_error", "redirect"}).Draw(rt, "mode")
		purls := rapid.SliceOfN(rapid.SampledFrom([]string{"pkg:npm/lodash@4.17.20", "pkg:pypi/django@3.2", "pkg:golang/golang.org/x/net@0.1.0", "pkg:maven/org.apache/log4j@2.14.0"}), 1, 4).Draw(rt, "purls")

		other := &secretRecorder{}
		otherSrv := httptest.NewServer(other)
		defer otherSrv.Close()
		rec := &secretRecorder{}
		switch mode {
		case "http_error":
			rec.fail = rapid.SampledFrom([]int{401, 403, 429, 500, 503}).Draw(rt, "status")
		case "redirect":
			rec.redirect = otherSrv.URL + "/stolen"
		}
		srv := httptest.NewServer(rec)
		defer srv.Close()

		e, err := graph.Open(context.Background(), graph.Config{
			Enabled: true, Dir: filepath.Join(t.TempDir(), "g"),
			Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		})
		if err != nil {
			rt.Fatal(err)
		}
		defer e.Close(context.Background())
		for _, p := range purls {
			if _, err := e.Ingest().Apply(context.Background(), batch.Batch{
				Collector: "test/packages",
				Entities: []batch.Entity{{
					Type:       "package",
					Identity:   map[string]string{"connection": "local", "scope": "repo1", "purl": p},
					Attributes: map[string]any{"name": p},
				}},
			}); err != nil {
				rt.Fatal(err)
			}
		}

		var logs bytes.Buffer
		cfg := bskgcache.Config{URL: srv.URL, Key: bskgcache.Key(key), RequestsPerMinute: 6000}
		opts := bskgcache.Options{Engine: e, Config: cfg, Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
		if mode == "transport_error" {
			opts.Looker = secretFailingLooker{key: key}
		}
		c := bskgcache.New(opts)
		c.RunOnce(context.Background())

		// Status route body.
		status, err := json.Marshal(c.Status())
		if err != nil {
			rt.Fatal(err)
		}
		// The key never prints, in any format, when a config value is formatted or encoded.
		cfgJSON, err := json.Marshal(cfg)
		if err != nil {
			rt.Fatal(err)
		}
		printed := fmt.Sprintf("%v|%+v|%#v|%s|%q|%x|%v", cfg, cfg, cfg, cfg.Key, cfg.Key, cfg.Key, &cfg)

		surfaces := map[string]string{
			"status":       string(status),
			"log":          logs.String(),
			"graph":        secretGraphDump(rt, e),
			"config.json":  string(cfgJSON),
			"config.print": printed,
		}
		for name, surface := range surfaces {
			if leaks := secretLeaks(surface, key); len(leaks) > 0 {
				rt.Fatalf("BSKG key leaked in %s", name)
			}
		}

		// Outgoing requests carry the key only as Authorization: Bearer to the configured host.
		reqs, auths := rec.snapshot()
		if mode == "transport_error" {
			if len(reqs) != 0 {
				rt.Fatalf("custom looker should not reach the server")
			}
			return
		}
		if len(reqs) == 0 {
			rt.Fatalf("no request reached the configured host")
		}
		for i, r := range reqs {
			if leaks := secretLeaks(r, key); len(leaks) > 0 {
				rt.Fatalf("key in URL, other headers or body of request %d: %s", i, r)
			}
			if auths[i] != "Bearer "+key {
				rt.Fatalf("request %d Authorization = %q, want Bearer with the key", i, auths[i])
			}
		}
		// A redirect must not carry the key to another host.
		oreqs, oauths := other.snapshot()
		for i, r := range oreqs {
			if leaks := secretLeaks(r+oauths[i], key); len(leaks) > 0 {
				rt.Fatalf("key sent to a host other than the configured one: %s", r)
			}
		}
		if mode == "redirect" && len(oreqs) != 0 {
			rt.Fatalf("redirect was followed: %d requests to the other host", len(oreqs))
		}
	})
}
