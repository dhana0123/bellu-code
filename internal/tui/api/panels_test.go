package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every panel route is an operation of api/openapi.json.
func TestPanelRoutesExistInOpenAPI(t *testing.T) {
	doc := loadOpenAPI(t)
	for _, r := range panelRoutes {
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

func TestPanelMethodsSendDeclaredRequests(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI())
		_, _ = w.Write([]byte(`{"data":[],"entries":[],"files":[]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "bellucode", "pw")
	ctx := context.Background()
	calls := []func() error{
		func() error { _, e := c.Tree(ctx, "s1", "src"); return e },
		func() error { _, e := c.File(ctx, "s1", "a b.go"); return e },
		func() error { _, e := c.Context(ctx, "s1"); return e },
		func() error { _, e := c.Stats(ctx, "s1"); return e },
		func() error { _, e := c.Background(ctx, "s1"); return e },
		func() error { _, e := c.Inbox(ctx, "s1"); return e },
		func() error { _, e := c.Shells(ctx); return e },
		func() error { _, e := c.Worktrees(ctx, "p1"); return e },
		func() error { _, e := c.Schedules(ctx, "s1"); return e },
		func() error { _, e := c.Artifacts(ctx, "s1"); return e },
		func() error { _, e := c.ArtifactPreview(ctx, "a1"); return e },
	}
	for i, f := range calls {
		if err := f(); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	want := []string{
		"GET /api/session/s1/tree?path=src",
		"GET /api/session/s1/file?path=a+b.go",
		"GET /api/session/s1/context",
		"GET /api/session/s1/stats",
		"GET /api/session/s1/background",
		"GET /api/session/s1/inbox",
		"GET /api/shell",
		"GET /api/worktree?project=p1",
		"GET /api/schedule?session_id=s1",
		"GET /api/artifact?session_id=s1",
		"GET /api/artifact/a1/preview",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
