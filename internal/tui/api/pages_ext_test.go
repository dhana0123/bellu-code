package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The routes of setup_ext.go and skillfile_ext.go exist in api/openapi.json.
func TestPagesExtOpenAPIRoutes(t *testing.T) {
	doc := loadOpenAPI(t)
	for _, r := range append([]route{rSetupStatus}, skillFileRoutes...) {
		ops, ok := doc.Paths[r.tmpl]
		if !ok {
			t.Errorf("%s %s: path is absent from api/openapi.json", r.method, r.tmpl)
			continue
		}
		if _, ok := ops[strings.ToLower(r.method)]; !ok {
			t.Errorf("%s %s: method is absent from api/openapi.json", r.method, r.tmpl)
		}
	}
}

type rec struct {
	mu   sync.Mutex
	hits []string
	body map[string]string
}

func newCore(t *testing.T, reply func(w http.ResponseWriter, r *http.Request)) (*Client, *rec) {
	t.Helper()
	rc := &rec{body: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc.mu.Lock()
		rc.hits = append(rc.hits, r.Method+" "+r.URL.RequestURI())
		rc.mu.Unlock()
		buf := new(strings.Builder)
		if r.Body != nil {
			b := make([]byte, 4096)
			n, _ := r.Body.Read(b)
			buf.Write(b[:n])
		}
		rc.mu.Lock()
		rc.body[r.Method+" "+r.URL.Path] = buf.String()
		rc.mu.Unlock()
		reply(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, "bellucode", "pw")
	if err != nil {
		t.Fatal(err)
	}
	return c, rc
}

func jsonReply(body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

func TestFindingStatusAndFilters(t *testing.T) {
	c, rc := newCore(t, jsonReply(`{"id":"f1","status":"in_progress","severity":"high","items":[]}`))
	ctx := context.Background()
	f, err := c.SetFindingStatus(ctx, "f1", "in_progress", "")
	if err != nil || f.Status != "in_progress" {
		t.Fatalf("%+v %v", f, err)
	}
	if rc.hits[0] != "POST /api/experimental/findings/f1/status" || !strings.Contains(rc.body["POST /api/experimental/findings/f1/status"], `"status":"in_progress"`) {
		t.Fatalf("hits %v body %v", rc.hits, rc.body)
	}
	if _, err := c.Findings(ctx, FindingsQuery{Severity: "high", Status: "open", Type: "vuln", Category: "secrets", Source: "s", Asset: "a", Sort: "-last_seen", Limit: 500, Cursor: "c1"}); err != nil {
		t.Fatal(err)
	}
	got := rc.hits[1]
	for _, want := range []string{"severity=high", "status=open", "type=vuln", "category=secrets", "source=s", "asset=a", "sort=-last_seen", "limit=500", "cursor=c1"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s lacks %s", got, want)
		}
	}
}

func TestBOMDocDecodesCoreFieldNames(t *testing.T) {
	c, _ := newCore(t, jsonReply(`{"kind":"ai","components":[{"type":"model","name":"gpt","version":"1","licenses":["MIT"],"locations":["a.py"]}],
		"incomplete":[{"provider":"aws","cause":"denied"}],"findings":[{"ID":"x","Rule":"r","Severity":"high","Component":"gpt","Version":"1","Message":"old"}]}`))
	d, err := c.BOMDoc(context.Background(), "ai")
	if err != nil || len(d.Components) != 1 || d.Components[0].Licenses[0] != "MIT" || d.Findings[0].Component != "gpt" || d.Findings[0].Severity != "high" || d.Incomplete[0].Provider != "aws" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestBOMDocNotFoundIsDetectable(t *testing.T) {
	c, _ := newCore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"ai bom is not enabled"}}`))
	})
	_, err := c.BOMDoc(context.Background(), "cloud")
	if !IsNotFound(err) {
		t.Fatalf("%v", err)
	}
	if got := RequestLine(err); got != "GET /api/experimental/bom/cloud 404" {
		t.Fatalf("request line %q", got)
	}
}

func TestScanActionsSendTheCoreRoutes(t *testing.T) {
	c, rc := newCore(t, jsonReply(`{"id":"j1","status":"queued","scanId":"ps_1","autoScan":true,"path":"/p"}`))
	ctx := context.Background()
	if j, err := c.StartScan(ctx, ScanRequest{Kind: "vulnerability", TargetType: "repository", TargetID: "/p"}); err != nil || j.ID != "j1" {
		t.Fatalf("%+v %v", j, err)
	}
	if s, err := c.StartProjectScan(ctx, "/p", true); err != nil || s.ScanID != "ps_1" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := c.CancelScan(ctx, "j1"); err != nil {
		t.Fatal(err)
	}
	if r, err := c.SetAutoScan(ctx, "/home/u/p", true); err != nil || !r.AutoScan {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := c.AddScanRoot(ctx, "/p"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveScanRoot(ctx, "/p"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"POST /api/experimental/scans", "POST /api/experimental/scans/projects", "POST /api/experimental/scans/j1/cancel",
		"PUT /api/experimental/scans/projects/%2Fhome%2Fu%2Fp/auto-scan", "POST /api/experimental/scans/roots", "DELETE /api/experimental/scans/roots?path=%2Fp",
	}
	for i := range want {
		if rc.hits[i] != want[i] {
			t.Errorf("hit %d = %q, want %q", i, rc.hits[i], want[i])
		}
	}
	if !strings.Contains(rc.body["PUT /api/experimental/scans/projects//home/u/p/auto-scan"], `"autoScan":true`) {
		t.Errorf("auto-scan body: %v", rc.body)
	}
}

func TestScanEventsReadsProgressEventsAndDone(t *testing.T) {
	c, rc := newCore(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: progress\ndata: {\"percent\":40}\n\n" +
			"id: 7\nevent: event\ndata: {\"seq\":7,\"kind\":\"engine\",\"engine\":\"sast\",\"status\":\"started\"}\n\n" +
			":keepalive\n\n" +
			"event: done\ndata: {\"status\":\"succeeded\"}\n\n"))
	})
	p, err := c.ScanEvents(context.Background(), "ps_1", 3, time.Second)
	if err != nil || p.Percent != 40 || !p.Done || p.Status != "succeeded" || len(p.Events) != 1 || p.LastSeq != 7 || p.Events[0].Engine != "sast" {
		t.Fatalf("%+v %v", p, err)
	}
	if rc.hits[0] != "GET /api/experimental/scans/ps_1/events" {
		t.Fatalf("%v", rc.hits)
	}
}

func TestScanEventsWindowEndsWithoutError(t *testing.T) {
	c, _ := newCore(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: progress\ndata: {\"percent\":10}\n\n"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	p, err := c.ScanEvents(context.Background(), "ps_1", 0, 150*time.Millisecond)
	if err != nil || p.Done || p.Percent != 10 {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestScanEventsUnknownScanIs404(t *testing.T) {
	c, _ := newCore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"scan not found"}}`))
	})
	_, err := c.ScanEvents(context.Background(), "nope", 0, time.Second)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 404 || RequestLine(err) != "GET /api/experimental/scans/{id}/events 404" {
		t.Fatalf("%v", err)
	}
}

func TestSetupSkillFileAndMCPAuth(t *testing.T) {
	c, rc := newCore(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"steps":{"provider":true,"intel":false,"project":true},"done":2,"finished":false,"dismissed":false}`))
		case strings.HasSuffix(r.URL.Path, "/file") && r.Method == "GET":
			_, _ = w.Write([]byte(`{"path":"/s/SKILL.md","text":"# hi","editable":true}`))
		case strings.HasSuffix(r.URL.Path, "/file"):
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"validation_failed","message":"front matter is missing"}}`))
		default:
			_, _ = w.Write([]byte(`{"url":"https://auth.example/x"}`))
		}
	})
	ctx := context.Background()
	st, err := c.SetupStatus(ctx)
	if err != nil || st.Done != 2 || !st.Steps.Provider || st.Steps.Intel || !st.Steps.Project {
		t.Fatalf("%+v %v", st, err)
	}
	f, err := c.SkillFile(ctx, "review")
	if err != nil || f.Text != "# hi" || !f.Editable {
		t.Fatalf("%+v %v", f, err)
	}
	_, err = c.WriteSkillFile(ctx, "review", "x")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Message != "front matter is missing" || RequestLine(err) != "PUT /api/skill/{name}/file 400" {
		t.Fatalf("%v", err)
	}
	a, err := c.MCPAuth(ctx, "docs")
	if err != nil || a.URL != "https://auth.example/x" {
		t.Fatalf("%+v %v", a, err)
	}
	want := []string{"GET /api/setup/status", "GET /api/skill/review/file", "PUT /api/skill/review/file", "POST /api/mcp/docs/auth"}
	for i := range want {
		if rc.hits[i] != want[i] {
			t.Errorf("hit %d = %q, want %q", i, rc.hits[i], want[i])
		}
	}
}

func TestRequestLineNamesTransportFailure(t *testing.T) {
	c, err := New("http://127.0.0.1:1", "u", "pw")
	if err != nil {
		t.Fatal(err)
	}
	_, e := c.SetupStatus(context.Background())
	if got := RequestLine(e); got != "GET /api/setup/status no answer" {
		t.Fatalf("%q (%v)", got, e)
	}
	if RequestLine(errors.New("x")) != "" {
		t.Fatal("a plain error has no request line")
	}
}
