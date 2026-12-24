package openrouter_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openrouter"
	"github.com/dhana0123/bellu-code/internal/core/provider/streamprop"
)

func TestSendsAttributionHeadersConfigWins(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	p := openrouter.New(openrouter.Config{BaseURL: srv.URL, APIKey: func() string { return "sk-secret" },
		Headers: map[string]string{"X-Title": "Mine"}, IdleTimeout: 5 * time.Second})
	_, _ = streamprop.Collect(p.Stream(context.Background(), provider.Request{Model: "m"}))
	if got.Get("X-Title") != "Mine" || got.Get("HTTP-Referer") == "" || got.Get("User-Agent") == "" {
		t.Fatalf("headers %v", got)
	}
}
