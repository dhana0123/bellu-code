package api

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

const testPassword = "s3cret-pw-value"

func TestBasicAuthIsSentAsHeaderOnly(t *testing.T) {
	var gotUser, gotPass, gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, _ = r.BasicAuth()
		gotURL = r.URL.String()
		_, _ = w.Write([]byte(`{"version":"1","links":{},"notices":[]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "bellucode", testPassword)
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotUser != "bellucode" || gotPass != testPassword {
		t.Fatalf("basic auth = %q/%q", gotUser, gotPass)
	}
	if strings.Contains(gotURL, testPassword) {
		t.Fatal("credential in URL")
	}
}

func TestNewRejectsCredentialsInURL(t *testing.T) {
	if _, err := New("http://u:p@127.0.0.1:1", "", ""); err == nil {
		t.Fatal("want error")
	}
	if _, err := New("127.0.0.1:1", "", ""); err == nil {
		t.Fatal("want error for missing scheme")
	}
}

func TestAPIErrorFromErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"error":{"code":"busy","message":"session is busy","retryable":false}}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "u", testPassword)
	err := c.Prompt(context.Background(), "s1", wire.PromptRequest{Text: "x"})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 409 || ae.Code != "busy" || ae.Message != "session is busy" {
		t.Fatalf("err = %#v", err)
	}
}

func TestAPIErrorFromPlainBodyAndUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "u", testPassword)
	err := c.Interrupt(context.Background(), "s1")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 401 || ae.Message != "nope" || !IsUnauthorized(err) {
		t.Fatalf("err = %#v", err)
	}
	if strings.Contains(err.Error(), testPassword) {
		t.Fatal("credential in error")
	}
}

func TestTransportErrorHasNoCredentialOrURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c, _ := New(url, "u", testPassword)
	_, err := c.Info(context.Background())
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), testPassword) || strings.Contains(err.Error(), url) {
		t.Fatalf("error leaks: %v", err)
	}
	basic := base64.StdEncoding.EncodeToString([]byte("u:" + testPassword))
	if strings.Contains(err.Error(), basic) {
		t.Fatal("encoded credential in error")
	}
}

func TestCancelledContextSurfacesContextError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "u", testPassword)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Info(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestPathValuesAreEscapedAndBodiesMatchContract(t *testing.T) {
	var path, body, rawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		rawQuery = r.URL.RawQuery
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(202)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "u", "p")
	ctx := context.Background()

	if err := c.Command(ctx, "a/b", "review", "the diff"); err != nil {
		t.Fatal(err)
	}
	if path != "/api/session/a%2Fb/command" || body != `{"name":"review","arguments":"the diff"}` {
		t.Fatalf("command: %s %s", path, body)
	}
	if err := c.Shell(ctx, "s", "ls -l"); err != nil || body != `{"command":"ls -l"}` {
		t.Fatalf("shell: %v %s", err, body)
	}
	if err := c.Prompt(ctx, "s", wire.PromptRequest{Text: "hi"}); err != nil || body != `{"text":"hi"}` {
		t.Fatalf("prompt: %v %s", err, body)
	}
	if err := c.ReplyPermission(ctx, "s", "r1", wire.PermissionReply{Reply: wire.ReplyReject}); err != nil ||
		path != "/api/session/s/permission/r1/reply" || body != `{"reply":"reject"}` {
		t.Fatalf("permission: %v %s %s", err, path, body)
	}
	if err := c.ReplyQuestion(ctx, "s", "q1", [][]string{{"a", "b"}}); err != nil || body != `{"answers":[["a","b"]]}` {
		t.Fatalf("question: %v %s", err, body)
	}
	if _, err := c.Upload(ctx, "s", "n.txt", "text/plain", strings.NewReader("hello")); err != nil ||
		body != `{"name":"n.txt","mime":"text/plain","data":"aGVsbG8="}` {
		t.Fatalf("upload: %v %s", err, body)
	}
	if _, err := c.FindFiles(ctx, "s", "ma in", 500); err != nil || rawQuery != "limit=50&query=ma+in" {
		t.Fatalf("find: %v %s", err, rawQuery)
	}
}

func TestMessagesDecodeParts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"message":{"id":"m1","session_id":"s","role":"user"},"parts":[{"id":"p1","type":"text","data":{"text":"hi"}}]}]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "u", "p")
	ms, err := c.Messages(context.Background(), "s")
	if err != nil || len(ms) != 1 || ms[0].Parts[0].Text() != "hi" {
		t.Fatalf("%v %+v", err, ms)
	}
}
