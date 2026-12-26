package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// shell.kill is an operation of api/openapi.json (Requirement 21.27).
func TestShellKillRouteIsInTheOpenAPIDocument(t *testing.T) {
	doc := loadOpenAPI(t)
	if _, ok := doc.Paths[rShellKill.tmpl]["post"]; !ok {
		t.Fatalf("%s %s is not in api/openapi.json", rShellKill.method, rShellKill.tmpl)
	}
}

func TestShellKillPostsToTheKillRoute(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.EscapedPath()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, err := New(srv.URL, "bellucode", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ShellKill(context.Background(), "sh 1"); err != nil {
		t.Fatal(err)
	}
	if got != "POST /api/shell/sh%201/kill" {
		t.Fatalf("request %q", got)
	}
}

func TestShellKillReturnsTheCoreMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"name":"NotFound","message":"shell sh1 not found"}}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "bellucode", "pw")
	err := c.ShellKill(context.Background(), "sh1")
	if err == nil || !strings.Contains(err.Error(), "shell sh1 not found") {
		t.Fatalf("error %v", err)
	}
}

func TestShellInfoReadsStartTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"a","command":"ls","session_id":"s","status":"running","started":1700000000000}]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "bellucode", "pw")
	list, err := c.Shells(context.Background())
	if err != nil || len(list) != 1 || list[0].Started != 1700000000000 {
		t.Fatalf("%+v %v", list, err)
	}
}
