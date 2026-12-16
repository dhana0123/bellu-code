package bskg

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRegisterReturnsKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != RegisterPath || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"name":"install-1","key":"bskg_k"}`))
	}))
	defer srv.Close()
	key, err := Register(context.Background(), srv.URL, 0, nil)
	if err != nil || key != "bskg_k" {
		t.Fatalf("got %q, %v", key, err)
	}
}

func TestRegisterErrorsMapToCauses(t *testing.T) {
	cases := map[int]string{http.StatusTooManyRequests: CauseRateLimited, http.StatusNotFound: CauseUnreachable}
	for code, want := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		_, err := Register(context.Background(), srv.URL, 0, nil)
		srv.Close()
		if Cause(err) != want {
			t.Errorf("status %d: cause %q, want %q", code, Cause(err), want)
		}
	}
	if _, err := Register(context.Background(), "http://example.com", 0, nil); Cause(err) != CauseNotConfigured {
		t.Errorf("plain http to a remote host must not be used: %v", err)
	}
}
