package route_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/route"
)

func TestProviderStreamsThroughCatalogBaseURL(t *testing.T) {
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	good := catalog.Model{ProviderID: "acme", ID: "m", Route: catalog.RouteFields{NPM: "@ai-sdk/openai-compatible", API: srv.URL + "/v1"}}
	bad := catalog.Model{ProviderID: "acme", ID: "x", Route: catalog.RouteFields{NPM: "@nope/unmapped", API: srv.URL}}
	all := map[string]catalog.Model{"m": good, "x": bad}
	f := route.Factory(route.Config{
		Lookup: func(_, id string) (catalog.Model, bool) { m, ok := all[id]; return m, ok },
		Models: func(pid string) []catalog.Model {
			if pid != "acme" {
				return nil
			}
			return []catalog.Model{good, bad}
		},
		Key: func(string) func() string { return func() string { return "k" } },
	})
	if _, ok := f("other"); ok {
		t.Fatal("fallback must only serve catalog providers")
	}
	p, ok := f("acme")
	if !ok || p.ID() != "acme" || !p.NeedsCredentials() {
		t.Fatalf("provider %v %v", p, ok)
	}
	if c, ok := p.(provider.Configured); !ok || !c.Configured() {
		t.Fatal("Configured must be true when a model routes")
	}
	var text string
	for part, err := range p.Stream(context.Background(), provider.Request{Model: "m"}) {
		if err != nil {
			t.Fatal(err)
		}
		if d, ok := part.(provider.TextDelta); ok {
			text += d.Text
		}
	}
	if text != "hi" || path != "/v1/chat/completions" || auth != "Bearer k" {
		t.Fatalf("text=%q path=%q auth=%q", text, path, auth)
	}
	for _, err := range p.Stream(context.Background(), provider.Request{Model: "x"}) {
		pe, ok := err.(*provider.Error)
		if !ok || pe.Kind != provider.KindUnknownModel {
			t.Fatalf("err %v", err)
		}
		return
	}
	t.Fatal("no error yielded")
}

func TestProviderNotConfiguredWhenNothingRoutes(t *testing.T) {
	bad := catalog.Model{ID: "x", Route: catalog.RouteFields{NPM: "@nope/unmapped"}}
	p, _ := route.Factory(route.Config{Models: func(string) []catalog.Model { return []catalog.Model{bad} }})("acme")
	if p.(provider.Configured).Configured() {
		t.Fatal("must not be configured")
	}
}
func TestConfigEndpointBeatsCatalogAPI(t *testing.T) {
	var hit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	m := catalog.Model{ProviderID: "deepseek", ID: "m", Route: catalog.RouteFields{NPM: "@ai-sdk/openai-compatible", API: "http://127.0.0.1:1/unreachable"}}
	endpoint := ""
	f := route.Factory(route.Config{
		Lookup:  func(_, _ string) (catalog.Model, bool) { return m, true },
		Models:  func(string) []catalog.Model { return []catalog.Model{m} },
		Key:     func(string) func() string { return func() string { return "k" } },
		Options: func(string) config.Provider { return config.Provider{Endpoint: endpoint} },
	})
	p, _ := f("deepseek")
	endpoint = srv.URL + "/proxy/deepseek"
	for range p.Stream(context.Background(), provider.Request{Model: "m"}) {
	}
	if hit != "/proxy/deepseek/chat/completions" {
		t.Fatalf("request path %q", hit)
	}
}
