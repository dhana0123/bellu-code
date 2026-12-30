package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// extRunner runs the page effects of task 22.10 against a Core double that
// records the requests.
func extRunner(t *testing.T, reply func(w http.ResponseWriter, r *http.Request)) (*Runner, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reply(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := api.New(srv.URL, "bellucode", "pw")
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{API: c}
	RegisterPageEffects(r, c)
	return r, &hits
}

func TestFindingsLoadAsksWithDefaultsAndFilters(t *testing.T) {
	r, hits := extRunner(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"id":"f1","status":"open"}],"nextCursor":"c2"}`))
	})
	out := r.Run(context.Background(), PageLoad(PageFindings, "", "gen", "3", "severity", "high", "asset", "a1", "cursor", "c1"))
	l, ok := out[0].(PageLoaded)
	d, ok2 := l.Data.(FindingsLoaded)
	if !ok || !ok2 || d.Gen != "3" || d.Page.NextCursor != "c2" || len(d.Page.Items) != 1 {
		t.Fatalf("%+v", out)
	}
	got := (*hits)[0]
	for _, w := range []string{"limit=500", "sort=-last_seen", "severity=high", "asset=a1", "cursor=c1"} {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %s", got, w)
		}
	}
}

func TestPageFailureCarriesTheRequestLine(t *testing.T) {
	r, _ := extRunner(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"findings are down"}}`))
	})
	out := r.Run(context.Background(), PageLoad(PageFindings, ""))
	f, ok := out[0].(PageFailed)
	if !ok || f.Err != "findings are down" || f.Request != "GET /api/experimental/findings 503" {
		t.Fatalf("%+v", out)
	}
	out = r.Run(context.Background(), PageAction(PageFindings, "", OpFindingStatus, "id", "f1", "status", "open", "field", "f1"))
	a, ok := out[0].(PageActionResult)
	if !ok || a.Err != "findings are down" || a.Request != "POST /api/experimental/findings/{id}/status 503" || a.Field != "f1" {
		t.Fatalf("%+v", out)
	}
}

func TestSetupAndSidebarEffects(t *testing.T) {
	r, hits := extRunner(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/setup/status":
			_, _ = w.Write([]byte(`{"steps":{"provider":true,"intel":true,"project":false},"done":2,"finished":false,"dismissed":false}`))
		case r.URL.Path == "/api/project":
			_, _ = w.Write([]byte(`{"data":[{"id":"p1","name":"alpha","current":true}]}`))
		case r.Method == "POST" && r.URL.Path == "/api/session":
			_, _ = w.Write([]byte(`{"id":"s9","project_id":"p1"}`))
		default:
			_, _ = w.Write([]byte(`{"data":[{"id":"s1","project_id":"p1","title":"one"}]}`))
		}
	})
	ctx := context.Background()
	if s, ok := r.Run(ctx, store.NewEffect(EffSetupStatus))[0].(SetupLoaded); !ok || s.Status.Done != 2 || s.Err != "" {
		t.Fatalf("setup %+v", s)
	}
	if p, ok := r.Run(ctx, store.NewEffect(EffSidebarProjects))[0].(SidebarProjectsLoaded); !ok || len(p.Projects) != 1 {
		t.Fatalf("projects %+v", p)
	}
	if s, ok := r.Run(ctx, store.NewEffect(EffSidebarSessions, "project_id", "p1"))[0].(SidebarSessionsLoaded); !ok || len(s.Sessions) != 1 || s.ProjectID != "p1" {
		t.Fatalf("sessions %+v", s)
	}
	if c, ok := r.Run(ctx, store.NewEffect(EffSidebarNewSession, "project_id", "p1"))[0].(SidebarSessionCreated); !ok || c.Session.ID != "s9" {
		t.Fatalf("created %+v", c)
	}
	want := []string{"GET /api/setup/status", "GET /api/vuln/source", "GET /api/project", "GET /api/session?project=p1", "POST /api/session"}
	for i, w := range want {
		if (*hits)[i] != w {
			t.Errorf("hit %d = %q, want %q", i, (*hits)[i], w)
		}
	}
}

func TestSetupFailureKeepsNoCount(t *testing.T) {
	r, _ := extRunner(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"setup is not available"}}`))
	})
	s, ok := r.Run(context.Background(), store.NewEffect(EffSetupStatus))[0].(SetupLoaded)
	if !ok || s.Err == "" || s.Request != "GET /api/setup/status 503" || s.Status.Done != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestStartEffectsRunInRegistrationOrder(t *testing.T) {
	startReg.mu.Lock()
	saved := startReg.list
	startReg.list = nil
	startReg.mu.Unlock()
	t.Cleanup(func() { startReg.mu.Lock(); startReg.list = saved; startReg.mu.Unlock() })
	RegisterStartEffects(func() []store.Effect { return []store.Effect{store.NewEffect("a")} })
	RegisterStartEffects(func() []store.Effect { return []store.Effect{store.NewEffect("b")} })
	got := startEffects()
	if len(got) != 2 || got[0].Kind != "a" || got[1].Kind != "b" {
		t.Fatalf("%+v", got)
	}
}

func TestConfigSetJSONKindWritesObjectsBoolsAndRemovals(t *testing.T) {
	var body string
	r, _ := extRunner(t, func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 512)
		n, _ := r.Body.Read(b)
		body = string(b[:n])
		_, _ = w.Write([]byte(`{}`))
	})
	for in, want := range map[string]string{
		`{"provider":"exa"}`: `{"websearch":{"provider":"exa"}}`,
		`false`:              `{"websearch":false}`,
		``:                   `{"websearch":null}`,
	} {
		out := r.Run(context.Background(), PageAction(PageSettings, "general", OpConfigSet, "path", `["websearch"]`, "kind", "json", "value", in, "field", "websearch"))
		if res := out[0].(PageActionResult); res.Err != "" {
			t.Fatalf("%q: %+v", in, res)
		}
		if body != want {
			t.Errorf("value %q sent %s, want %s", in, body, want)
		}
	}
	out := r.Run(context.Background(), PageAction(PageSettings, "general", OpConfigSet, "path", `["websearch"]`, "kind", "json", "value", "{not json", "field", "websearch"))
	if res := out[0].(PageActionResult); res.Err == "" {
		t.Fatal("a value that is not JSON was sent")
	}
}
