package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Every route of the dialog extension exists in api/openapi.json, and each
// client method sends exactly the route it declares.
func TestExt21RoutesExistAndAreSent(t *testing.T) {
	doc := loadOpenAPI(t)
	for _, r := range ext21Routes {
		ops, ok := doc.Paths[r.tmpl]
		if !ok {
			t.Errorf("%s %s: path is absent from api/openapi.json", r.method, r.tmpl)
			continue
		}
		if _, ok := ops[strings.ToLower(r.method)]; !ok {
			t.Errorf("%s %s: method is absent from api/openapi.json", r.method, r.tmpl)
		}
	}
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"m","status":"connected","tools":2,"cursor":5,"size":5,"output":"hello"}`))
	}))
	defer srv.Close()
	c, err := New(srv.URL, "bellucode", "pw")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, err := c.MCPConnectStatus(ctx, "m")
	if err != nil || st.Status != "connected" || st.Tools != 2 {
		t.Fatalf("connect: %+v %v", st, err)
	}
	if _, err := c.MCPDisconnectStatus(ctx, "m"); err != nil {
		t.Fatal(err)
	}
	if err := c.ActivateSkill(ctx, "s1", "review"); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateWorktree(ctx, WorktreeCreate{Branch: "b", SessionID: "s1"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveWorktree(ctx, "/w", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetSessionDirectory(ctx, "s1", "/w"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ShellRecord(ctx, "sh1"); err != nil {
		t.Fatal(err)
	}
	pg, err := c.ShellOutputFrom(ctx, "sh1", 12, 100)
	if err != nil || pg.Output != "hello" || pg.Cursor != 5 {
		t.Fatalf("output: %+v %v", pg, err)
	}
	want := []string{
		"POST /api/mcp/m/connect", "POST /api/mcp/m/disconnect", "POST /api/session/s1/skill",
		"POST /api/worktree", "POST /api/worktree/remove", "PATCH /api/session/s1/directory",
		"GET /api/shell/sh1", "GET /api/shell/sh1/output?cursor=12&limit=100",
	}
	if len(hits) != len(want) {
		t.Fatalf("hits %v", hits)
	}
	for i := range want {
		if hits[i] != want[i] {
			t.Errorf("hit %d = %q, want %q", i, hits[i], want[i])
		}
	}
}
