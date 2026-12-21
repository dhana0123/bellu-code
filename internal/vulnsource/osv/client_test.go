package osv

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func noSleep(slept *[]time.Duration) func(context.Context, time.Duration) error {
	return func(ctx context.Context, d time.Duration) error {
		*slept = append(*slept, d)
		return ctx.Err()
	}
}

func TestQueryBatchChunksAndPages(t *testing.T) {
	var mu sync.Mutex
	var sizes []int
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Queries []map[string]any `json:"queries"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		sizes = append(sizes, len(req.Queries))
		ua = r.Header.Get("User-Agent")
		mu.Unlock()
		type res struct {
			Vulns []map[string]string `json:"vulns,omitempty"`
			Next  string              `json:"next_page_token,omitempty"`
		}
		out := make([]res, len(req.Queries))
		for i, q := range req.Queries {
			pkg := q["package"].(map[string]any)
			if pkg["name"] == "paged" {
				if q["page_token"] == nil {
					out[i] = res{Vulns: []map[string]string{{"id": "A-1"}}, Next: "t2"}
				} else {
					out[i] = res{Vulns: []map[string]string{{"id": "A-2"}, {"id": "A-1"}}}
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"results": out})
	}))
	defer srv.Close()
	c := New(Options{BaseURL: srv.URL, Version: "1.2.3"})
	qs := make([]Query, 1001)
	for i := range qs {
		qs[i] = Query{Name: fmt.Sprintf("p%d", i), Ecosystem: "npm", Version: "1.0.0"}
	}
	qs[5].Name = "paged"
	res, err := c.QueryBatch(context.Background(), qs)
	if err != nil {
		t.Fatal(err)
	}
	if len(sizes) != 3 || sizes[0] != 1000 || sizes[1] != 1 || sizes[2] != 1 {
		t.Fatalf("batch sizes %v", sizes)
	}
	if got := strings.Join(res[5].IDs, ","); got != "A-1,A-2" {
		t.Fatalf("ids %q", got)
	}
	if len(res[0].IDs) != 0 || res[0].Err != nil {
		t.Fatalf("clean query: %+v", res[0])
	}
	if ua != "bellu/1.2.3" {
		t.Fatalf("ua %q", ua)
	}
}

func TestRequestBodyHasOnlyPackageIdentity(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected auth header")
		}
		io.WriteString(w, `{"results":[{}]}`)
	}))
	defer srv.Close()
	c := New(Options{BaseURL: srv.URL})
	if _, err := c.QueryBatch(context.Background(), []Query{{"lodash", "npm", "4.17.0"}}); err != nil {
		t.Fatal(err)
	}
	want := `{"queries":[{"package":{"name":"lodash","ecosystem":"npm"},"version":"4.17.0"}]}`
	if body != want {
		t.Fatalf("body %s", body)
	}
}

func TestRetriesThenSucceeds(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		io.WriteString(w, `{"results":[{"vulns":[{"id":"X"}]}]}`)
	}))
	defer srv.Close()
	var slept []time.Duration
	c := New(Options{BaseURL: srv.URL, Sleep: noSleep(&slept)})
	res, err := c.QueryBatch(context.Background(), []Query{{"a", "npm", "1"}})
	if err != nil || res[0].Err != nil || len(res[0].IDs) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	if n.Load() != 3 || len(slept) != 2 || slept[0] != 500*time.Millisecond || slept[1] != time.Second {
		t.Fatalf("attempts %d slept %v", n.Load(), slept)
	}
}

func TestGivesUpAfterThreeAttemptsAndNoRetryOn4xx(t *testing.T) {
	var n atomic.Int32
	status := 500
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	var slept []time.Duration
	c := New(Options{BaseURL: srv.URL, Sleep: noSleep(&slept)})
	res, _ := c.QueryBatch(context.Background(), []Query{{"a", "npm", "1"}})
	var e *Error
	if e, _ = res[0].Err.(*Error); e == nil || e.Cause != CauseOSVError || n.Load() != 3 {
		t.Fatalf("err %v attempts %d", res[0].Err, n.Load())
	}
	n.Store(0)
	status = 400
	res, _ = c.QueryBatch(context.Background(), []Query{{"a", "npm", "1"}})
	if res[0].Err == nil || n.Load() != 1 {
		t.Fatalf("400 attempts %d", n.Load())
	}
}

func TestTimeoutCause(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	defer close(release)
	var slept []time.Duration
	c := New(Options{BaseURL: srv.URL, Timeout: 20 * time.Millisecond, Sleep: noSleep(&slept)})
	res, _ := c.QueryBatch(context.Background(), []Query{{"a", "npm", "1"}})
	e, _ := res[0].Err.(*Error)
	if e == nil || e.Cause != CauseTimeout {
		t.Fatalf("err %v", res[0].Err)
	}
}

func TestConnectionFailureCause(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	var slept []time.Duration
	c := New(Options{BaseURL: url, Sleep: noSleep(&slept)})
	res, _ := c.QueryBatch(context.Background(), []Query{{"a", "npm", "1"}})
	e, _ := res[0].Err.(*Error)
	if e == nil || e.Cause != CauseConnection {
		t.Fatalf("err %v", res[0].Err)
	}
}

func TestContextCancelStopsBackoff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	c := New(Options{BaseURL: srv.URL, Sleep: func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}})
	if _, err := c.QueryBatch(ctx, []Query{{"a", "npm", "1"}}); err != context.Canceled {
		t.Fatalf("err %v", err)
	}
}

func TestNoRedirects(t *testing.T) {
	var hit atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit.Store(true) }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	c := New(Options{BaseURL: srv.URL})
	res, _ := c.QueryBatch(context.Background(), []Query{{"a", "npm", "1"}})
	if res[0].Err == nil || hit.Load() {
		t.Fatalf("redirect followed or accepted: %v", res[0].Err)
	}
}

func TestResponseSizeCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"results":[{}],"pad":"`)
		io.WriteString(w, strings.Repeat("x", MaxResponseBytes))
		io.WriteString(w, `"}`)
	}))
	defer srv.Close()
	c := New(Options{BaseURL: srv.URL})
	res, _ := c.QueryBatch(context.Background(), []Query{{"a", "npm", "1"}})
	if res[0].Err == nil {
		t.Fatal("oversized response accepted")
	}
}

func TestGetVulnsOncePerIDAndDropsSeverity(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		io.WriteString(w, `{"id":"GHSA-1","summary":"bad","aliases":["CVE-1"],
		 "severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N"}],
		 "database_specific":{"severity":"CRITICAL"},
		 "affected":[{"package":{"name":"lodash","ecosystem":"npm"},
		  "ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"4.17.21"},{"fixed":"4.17.21"}]}]},
		  {"package":{"name":"other","ecosystem":"npm"},"ranges":[{"events":[{"fixed":"9"}]}]}]}`)
	}))
	defer srv.Close()
	c := New(Options{BaseURL: srv.URL})
	got, errs, err := c.GetVulns(context.Background(), []string{"GHSA-1", "GHSA-1", "bad id/../x"})
	if err != nil {
		t.Fatal(err)
	}
	if hits["/v1/vulns/GHSA-1"] != 1 || len(hits) != 1 {
		t.Fatalf("hits %v", hits)
	}
	if errs["bad id/../x"] == nil {
		t.Fatal("invalid id accepted")
	}
	v := got["GHSA-1"]
	if v.Summary != "bad" || len(v.Aliases) != 1 {
		t.Fatalf("%+v", v)
	}
	if f := v.FixedVersions("npm", "lodash"); len(f) != 1 || f[0] != "4.17.21" {
		t.Fatalf("fixed %v", f)
	}
	enc, _ := json.Marshal(v)
	for _, s := range []string{"severity", "CVSS", "CRITICAL", "database_specific"} {
		if strings.Contains(string(enc), s) {
			t.Fatalf("severity data %q survived decoding: %s", s, enc)
		}
	}
}

func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{"GHSA-abcd-1234": true, "CVE-2021-1": true, "a:b_c.d": true, "": false, "a/b": false, "a b": false, strings.Repeat("a", 129): false, strings.Repeat("a", 128): true} {
		if ValidID(id) != want {
			t.Errorf("%q", id)
		}
	}
}
