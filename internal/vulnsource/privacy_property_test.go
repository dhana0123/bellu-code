package vulnsource

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
	"pgregory.net/rapid"
)

type p3Req struct {
	method, uri string
	header      http.Header
	body        []byte
}

type p3Server struct {
	mu   sync.Mutex
	reqs []p3Req
}

func (s *p3Server) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.reqs = append(s.reqs, p3Req{r.Method, r.URL.RequestURI(), r.Header.Clone(), body})
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/v1/querybatch" {
		var req struct {
			Queries []json.RawMessage `json:"queries"`
		}
		_ = json.Unmarshal(body, &req)
		results := make([]map[string]any, len(req.Queries))
		for i := range req.Queries {
			results[i] = map[string]any{}
			if i%2 == 0 {
				results[i]["vulns"] = []map[string]string{{"id": fmt.Sprintf("GHSA-p3-%d", i)}}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/vulns/")
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "summary": "s", "aliases": []string{"CVE-1"}})
}

type p3CtxKey string

var p3Allowed = map[string]bool{
	"User-Agent": true, "Accept": true, "Content-Type": true,
	"Accept-Encoding": true, "Content-Length": true,
}

// Feature: onboarding-and-vuln-sources, Property 3: Outbound requests carry only package identity
// **Validates: Requirements 10.2, 11.5**
func TestProperty3OutboundRequestsCarryOnlyPackageIdentity(t *testing.T) {
	bg := context.Background()
	db, err := session.Open(bg, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := NewCache(db)
	srv := &p3Server{}
	ts := httptest.NewServer(http.HandlerFunc(srv.handler))
	defer ts.Close()
	client := osv.New(osv.Options{BaseURL: ts.URL, Version: "test"})

	ecos := []string{"npm", "pypi", "golang", "cargo"}
	iter := 0
	rapid.Check(t, func(rt *rapid.T) {
		iter++
		srv.mu.Lock()
		srv.reqs = nil
		srv.mu.Unlock()

		ctxGen := rapid.StringMatching(`CTX[A-Za-z0-9]{8,16}`)
		nctx := rapid.IntRange(1, 6).Draw(rt, "nctx")
		var secrets []string
		for i := 0; i < nctx; i++ {
			secrets = append(secrets, ctxGen.Draw(rt, "ctx")+fmt.Sprintf("%d", i))
		}
		pick := func() string { return secrets[rapid.IntRange(0, len(secrets)-1).Draw(rt, "pick")] }

		n := rapid.IntRange(1, 8).Draw(rt, "n")
		var pkgs []Package
		for i := 0; i < n; i++ {
			eco := rapid.SampledFrom(ecos).Draw(rt, "eco")
			name := rapid.StringMatching(`[a-z][a-z0-9_-]{2,10}`).Draw(rt, "name") + fmt.Sprintf("-%d-%d", iter, i)
			ver := rapid.StringMatching(`[0-9]{1,2}\.[0-9]{1,2}\.[0-9]{1,2}`).Draw(rt, "ver")
			purl := fmt.Sprintf("pkg:%s/%s@%s?repository_url=%s&path=%s#%s", eco, name, ver, pick(), pick(), pick())
			pkgs = append(pkgs, Package{Ecosystem: eco, Name: name, Version: ver, Purl: purl})
		}

		ctx := bg
		for i, s := range secrets {
			ctx = context.WithValue(ctx, p3CtxKey(fmt.Sprintf("k%d", i)), s)
		}
		now := time.Now().Add(time.Duration(iter) * 48 * time.Hour)
		ck := NewChecker(CheckerDeps{OSV: client, Cache: cache, Now: func() time.Time { return now }})
		out := ck.Check(ctx, pkgs)
		if len(out.Gaps) != 0 {
			rt.Fatalf("unexpected gaps: %+v", out.Gaps)
		}

		srv.mu.Lock()
		reqs := append([]p3Req(nil), srv.reqs...)
		srv.mu.Unlock()
		if len(reqs) == 0 {
			rt.Fatal("no requests recorded")
		}
		for _, r := range reqs {
			var hdr bytes.Buffer
			for k, vs := range r.header {
				if !p3Allowed[http.CanonicalHeaderKey(k)] {
					rt.Fatalf("unexpected header %q", k)
				}
				hdr.WriteString(k + ": " + strings.Join(vs, ",") + "\n")
			}
			switch {
			case r.method == http.MethodPost && r.uri == "/v1/querybatch":
				dec := json.NewDecoder(bytes.NewReader(r.body))
				dec.DisallowUnknownFields()
				var req struct {
					Queries []struct {
						Package struct {
							Name      string `json:"name"`
							Ecosystem string `json:"ecosystem"`
						} `json:"package"`
						Version   string `json:"version"`
						PageToken string `json:"page_token"`
					} `json:"queries"`
				}
				if err := dec.Decode(&req); err != nil {
					rt.Fatalf("body not strict identity shape: %v: %s", err, r.body)
				}
				if dec.More() {
					rt.Fatal("trailing data in body")
				}
				// every key at the query and package level must be an expected one
				var raw struct {
					Queries []map[string]json.RawMessage `json:"queries"`
				}
				_ = json.Unmarshal(r.body, &raw)
				for _, q := range raw.Queries {
					for k := range q {
						if k != "package" && k != "version" && k != "page_token" {
							rt.Fatalf("unexpected query key %q", k)
						}
					}
				}
			case r.method == http.MethodGet && strings.HasPrefix(r.uri, "/v1/vulns/"):
				id := strings.TrimPrefix(r.uri, "/v1/vulns/")
				if !osv.ValidID(id) || len(r.body) != 0 {
					rt.Fatalf("bad vulns request %s body=%q", r.uri, r.body)
				}
			default:
				rt.Fatalf("unexpected request %s %s", r.method, r.uri)
			}
			for _, s := range secrets {
				if strings.Contains(r.uri, s) || bytes.Contains(r.body, []byte(s)) || strings.Contains(hdr.String(), s) {
					rt.Fatalf("context string %q leaked in %s %s", s, r.method, r.uri)
				}
			}
		}
	})
}

// Feature: onboarding-and-vuln-sources, Property 3: Outbound requests carry only package identity
// **Validates: Requirements 10.2, 11.5**
func TestProperty3EngineParamsCarryOnlyURLAndKey(t *testing.T) {
	want := []string{"BSKGURL", "CacheKey", "Key", "NoOSVFallback"}
	var got []string
	rt0 := reflect.TypeOf(EngineParams{})
	for i := 0; i < rt0.NumField(); i++ {
		got = append(got, rt0.Field(i).Name)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("EngineParams fields = %v, want %v", got, want)
	}

	rapid.Check(t, func(rt *rapid.T) {
		secret := rapid.StringMatching(`CTX[A-Za-z0-9]{8,16}`).Draw(rt, "ctx")
		intel := rapid.Bool().Draw(rt, "intel")
		hostedURL := "https://" + rapid.StringMatching(`[a-z]{3,10}`).Draw(rt, "host") + ".example"
		graphURL := "https://" + rapid.StringMatching(`[a-z]{3,10}`).Draw(rt, "ghost") + ".example"
		r := &Resolver{
			IntelValid: func() bool { return intel },
			GraphURL:   func() string { return graphURL },
			GraphKey:   func() string { return "gk" },
			HostedURL:  func() string { return hostedURL },
			HostedKey:  func() string { return "hk" },
		}
		ctx := context.WithValue(context.Background(), p3CtxKey("project"), secret)
		plan, err := r.Plan(ctx)
		if err != nil {
			rt.Fatal(err)
		}
		if plan.Engine == nil || plan.Checker != nil {
			rt.Fatalf("full source plan shape wrong: %+v", plan)
		}
		e := plan.Engine
		wantURL, wantKey, wantKind := graphURL, "gk", KindSelfHosted
		if intel {
			wantURL, wantKey, wantKind = hostedURL, "hk", KindHosted
		}
		if e.BSKGURL != wantURL || e.Key() != wantKey || !e.NoOSVFallback || e.CacheKey != string(wantKind) {
			rt.Fatalf("engine params = %+v", e)
		}
		v := reflect.ValueOf(*e)
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).Kind() == reflect.String && strings.Contains(v.Field(i).String(), secret) {
				rt.Fatalf("context leaked in field %s", v.Type().Field(i).Name)
			}
		}
	})
}
