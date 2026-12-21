package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/vulnsource"
)

// p12Keys is an in-memory KeyStore whose operations can fail. Its errors
// quote the key, as a careless storage layer might.
type p12Keys struct {
	mu   sync.Mutex
	key  string
	has  bool
	fail atomic.Bool
}

func (k *p12Keys) Get(context.Context) (config.Secret, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return config.Secret(k.key), k.has, nil
}

func (k *p12Keys) Put(_ context.Context, s config.Secret) error {
	if k.fail.Load() {
		return errors.New("vault write failed for " + s.Reveal())
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.key, k.has = s.Reveal(), true
	return nil
}

func (k *p12Keys) Delete(context.Context) error {
	if k.fail.Load() {
		return errors.New("vault delete failed")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.key, k.has = "", false
	return nil
}

type p12URLs struct {
	mu   sync.Mutex
	url  string
	has  bool
	fail atomic.Bool
}

func (u *p12URLs) Get(context.Context) (string, bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.url, u.has, nil
}

func (u *p12URLs) Set(_ context.Context, s string) error {
	if u.fail.Load() {
		return errors.New("config write failed")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.url, u.has = s, true
	return nil
}

func (u *p12URLs) Clear(context.Context) error {
	if u.fail.Load() {
		return errors.New("config clear failed")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.url, u.has = "", false
	return nil
}

type p12Gaps struct{ key *string }

func (g p12Gaps) Gaps(_ context.Context, a string) ([]vulnsource.GapRow, error) {
	if a == "bad" {
		return nil, errors.New("cache read failed near " + *g.key)
	}
	return []vulnsource.GapRow{{Purl: "pkg:npm/a@1", Name: "a", Cause: "network_unavailable"}}, nil
}

// Feature: onboarding-and-vuln-sources, Property 12: The Own_Graph key is never returned
//
// **Validates: Requirements 9.4**
func TestProperty12OwnGraphKeyIsNeverReturned(t *testing.T) {
	logs := secretCaptureLogs(t)
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		key := p13Secret("owngraph").Draw(rt, "key")
		var mode atomic.Int32 // 0 ok, 1 401, 2 500, 3 not JSON
		bskg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Failures echo every request header, so the key is in the upstream reply.
			var echo strings.Builder
			for k, v := range r.Header {
				echo.WriteString(k + "=" + strings.Join(v, ",") + ";")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Echo", echo.String())
			switch mode.Load() {
			case 1:
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":"` + echo.String() + `"}`))
			case 2:
				w.WriteHeader(500)
				_, _ = w.Write([]byte(`{"error":"` + echo.String() + `"}`))
			case 3:
				_, _ = w.Write([]byte("<html>" + echo.String()))
			default:
				_, _ = w.Write([]byte(`{"graph":{"version":"1"},"items":[],"nextCursor":""}`))
			}
		}))
		defer bskg.Close()

		keys, urls := &p12Keys{}, &p12URLs{}
		e.core.d.OwnGraph = vulnsource.NewOwnGraph(keys, urls, nil)
		e.core.d.VulnSource = &vulnsource.Resolver{
			GraphURL: func() string { u, _, _ := urls.Get(context.Background()); return u },
			GraphKey: func() string { k, _, _ := keys.Get(context.Background()); return k.Reveal() },
		}
		e.core.d.VulnGaps = p12Gaps{key: &key}
		e.core.d.AssetID = func(root string) (string, error) { return root, nil }

		var surfaces []string
		take := func(name string, rec *httptest.ResponseRecorder) {
			var b strings.Builder
			b.WriteString(name + " " + rec.Body.String())
			for k, v := range rec.Header() {
				b.WriteString(" " + k + ": " + strings.Join(v, ","))
			}
			surfaces = append(surfaces, b.String())
		}
		bodies := func() string {
			url := bskg.URL
			if rapid.Int().Draw(rt, "badURL")%7 == 0 {
				url = "ftp://" + key + ".example"
			}
			b, _ := json.Marshal(map[string]string{"url": url, "key": key})
			return string(b)
		}

		steps := rapid.SliceOfN(rapid.IntRange(0, 6), 5, 25).Draw(rt, "steps")
		for _, s := range steps {
			mode.Store(int32(rapid.IntRange(0, 3).Draw(rt, "mode")))
			keys.fail.Store(rapid.IntRange(0, 3).Draw(rt, "keyFail") == 0)
			urls.fail.Store(rapid.IntRange(0, 3).Draw(rt, "urlFail") == 0)
			switch s {
			case 0:
				take("test", e.do("POST", "/api/vuln/graph/test", bodies()))
			case 1:
				take("save", e.do("PUT", "/api/vuln/graph", bodies()))
			case 2:
				take("remove", e.do("DELETE", "/api/vuln/graph", ""))
			case 3:
				take("get", e.do("GET", "/api/vuln/graph", ""))
			case 4:
				if rapid.Bool().Draw(rt, "setupNil") {
					e.core.d.Setup = nil
				} else {
					var setupErr error
					if rapid.Bool().Draw(rt, "setupFail") {
						setupErr = errors.New("setup failed " + key)
					}
					e.core.d.Setup = fakeSetup{err: setupErr}
				}
				take("setup.status", e.do("GET", "/api/setup/status", ""))
			case 5:
				take("vuln.source", e.do("GET", "/api/vuln/source", ""))
			default:
				asset := "a1"
				if rapid.Bool().Draw(rt, "gapsFail") {
					asset = "bad"
				}
				take("vuln.gaps", e.do("GET", "/api/vuln/gaps?asset="+asset, ""))
			}
		}
		// A final save that succeeds makes sure the key was stored while checked.
		mode.Store(0)
		keys.fail.Store(false)
		urls.fail.Store(false)
		take("save.final", e.do("PUT", "/api/vuln/graph", bodies()))
		take("get.final", e.do("GET", "/api/vuln/graph", ""))
		take("source.final", e.do("GET", "/api/vuln/source", ""))
		take("setup.final", e.do("GET", "/api/setup/status", ""))

		for _, s := range surfaces {
			if leaks := secretLeaks(s, key); len(leaks) > 0 {
				rt.Fatalf("key leaked in response: %s", s)
			}
		}
		if leaks := secretLeaks(logs.String(), key); len(leaks) > 0 {
			rt.Fatalf("key leaked in log")
		}
	})
}
