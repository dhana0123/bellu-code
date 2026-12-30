package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInboxRoutesAreInTheOpenAPIDocument(t *testing.T) {
	doc := loadOpenAPI(t)
	for _, r := range []route{rInboxUpdate, rInboxCancel} {
		if _, ok := doc.Paths[r.tmpl][lower(r.method)]; !ok {
			t.Fatalf("%s %s is not in api/openapi.json", r.method, r.tmpl)
		}
	}
}

func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

func TestInboxMoveAndCancelRequests(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.EscapedPath()+" "+string(b))
		if r.Method == "DELETE" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"i 1","session_id":"s","seq":2,"kind":"prompt","delivery":"queue","status":"pending","time_created":1}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "bellucode", "pw")
	ctx := context.Background()
	it, err := c.InboxMove(ctx, "s", "i 1", MoveUp)
	if err != nil || it.Seq != 2 {
		t.Fatalf("move: %v %+v", err, it)
	}
	if err := c.InboxCancel(ctx, "s", "i 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InboxMove(ctx, "s", "i", "sideways"); err == nil {
		t.Fatal("bad direction accepted")
	}
	want := []string{`PATCH /api/session/s/inbox/i%201 {"move":"up"}`, `DELETE /api/session/s/inbox/i%201 `}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("requests %q", got)
	}
}

func TestIsConflict(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"name":"Conflict","message":"item already sent"}}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "bellucode", "pw")
	err := c.InboxCancel(context.Background(), "s", "i")
	if !IsConflict(err) || err.Error() == "" {
		t.Fatalf("err %v", err)
	}
	if IsConflict(nil) {
		t.Fatal("nil is not a conflict")
	}
}
