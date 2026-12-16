package catalog

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	catalogdata "github.com/dhana0123/bellu-code/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
)

func newTest(t *testing.T, url string) (*Catalog, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	c, err := New(Options{URL: url, Logger: log.New(&buf, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	return c, &buf
}

func TestBundledSnapshotIsComplete(t *testing.T) {
	s, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	for pid, p := range s {
		for mid, m := range p.Models {
			if m.Name == "" || m.Limit.Context <= 0 || m.Limit.Output <= 0 {
				t.Errorf("%s/%s is missing required fields: %+v", pid, mid, m)
			}
		}
	}
}

// The name is assembled at run time so this file does not contain it.
func TestBundledSnapshotHasNoForbiddenName(t *testing.T) {
	if strings.Contains(strings.ToLower(string(catalogdata.Snapshot)), "open"+"code") {
		t.Fatal("snapshot contains a forbidden identifier")
	}
}

func TestParseSkipsMalformedModels(t *testing.T) {
	s, err := Parse([]byte(`{"providers":{"p":{"models":{
		"good":{"name":"Good","limit":{"context":10,"output":5}},
		"neg":{"limit":{"context":-1}},
		"bad":"nope"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(s["p"].Models) != 1 || s["p"].Models["good"].Name != "Good" {
		t.Fatalf("got %+v", s)
	}
	if _, err := Parse([]byte(`{"providers":{}}`)); err == nil {
		t.Fatal("empty catalog should fail")
	}
	if _, err := Parse([]byte(`<html>`)); err == nil {
		t.Fatal("non-JSON should fail")
	}
}

func TestMergeOverridesAndAdds(t *testing.T) {
	base, _ := Parse([]byte(`{"providers":{"p":{"name":"P","models":{"m":{"name":"M","limit":{"context":10,"output":5},"cost":{"input":1,"output":2},"capabilities":{"tools":true,"input":["text"]}}}}}}`))
	out0 := base["p"].Models["m"]
	price := 9.0
	off := false
	got := Merge(base, map[string]config.Provider{
		"p": {Models: map[string]config.ModelOverride{
			"m":   {Name: "X", Cost: &config.ModelCost{Input: &price}, Capabilities: &config.ModelCapabilities{Tools: &off, Input: []string{"text", "image"}}},
			"new": {Limit: &config.ModelLimit{Context: 7}},
		}},
		"q": {Models: map[string]config.ModelOverride{"z": {}}},
	})
	if len(got) != 3 {
		t.Fatalf("want 3 models, got %+v", got)
	}
	m := got[0]
	if m.Name != "X" || m.Cost.Input != 9 || m.Cost.Output != 2 || m.Limit.Context != 10 || m.Capabilities.Tools || !m.Capabilities.Attachment {
		t.Fatalf("bad merge: %+v", m)
	}
	if got[1].Name != "new" || got[1].Limit.Context != 7 || got[2].ProviderID != "q" {
		t.Fatalf("bad added models: %+v", got[1:])
	}
	if base["p"].Models["m"].Name != out0.Name || base["p"].Models["m"].Cost.Input != 1 || len(base["p"].Models["m"].Capabilities.Input) != 1 {
		t.Fatal("snapshot was modified")
	}
}

func TestRefreshRemoteAndFallback(t *testing.T) {
	good := `{"providers":{"r":{"models":{"m":{"name":"Remote","limit":{"context":1,"output":1}}}}}}`
	body := good
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c, buf := newTest(t, srv.URL)
	if err := c.Refresh(context.Background()); err != nil || !c.Remote() {
		t.Fatalf("remote refresh: %v", err)
	}
	if _, ok := c.Snapshot()["r"]; !ok {
		t.Fatal("remote snapshot not used")
	}

	body = "not json"
	if err := c.Refresh(context.Background()); err == nil || c.Remote() {
		t.Fatal("bad content should fall back")
	}
	if _, ok := c.Snapshot()["anthropic"]; !ok {
		t.Fatal("bundled snapshot not restored")
	}
	if !strings.Contains(buf.String(), "cannot be parsed") {
		t.Fatalf("warning missing cause: %q", buf.String())
	}
}

func TestRefreshCauses(t *testing.T) {
	for url, want := range map[string]string{
		"":                   "not set",
		"ftp://x/y":          "absolute http or https",
		"http://127.0.0.1:1": "fetch failed",
	} {
		c, buf := newTest(t, url)
		if err := c.Refresh(context.Background()); err == nil || !strings.Contains(buf.String(), want) {
			t.Errorf("url %q: err=%v log=%q", url, err, buf.String())
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "x", http.StatusInternalServerError)
	}))
	defer srv.Close()
	c, buf := newTest(t, srv.URL)
	_ = c.Refresh(context.Background())
	if !strings.Contains(buf.String(), "HTTP 500") {
		t.Fatalf("log=%q", buf.String())
	}
}

func TestRunRefreshesPeriodically(t *testing.T) {
	hits := make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits <- struct{}{}
		http.Error(w, "x", http.StatusBadGateway)
	}))
	defer srv.Close()
	c, _ := newTest(t, srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.runEvery(ctx, 10*time.Millisecond); close(done) }()
	for i := 0; i < 3; i++ {
		select {
		case <-hits:
		case <-time.After(5 * time.Second):
			t.Fatal("no periodic fetch")
		}
	}
	cancel()
	<-done
}
