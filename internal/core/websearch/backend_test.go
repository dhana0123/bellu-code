package websearch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "sk-test-secret-123"

const exaSample = "Title: First page\nURL: https://one.test/a\nPublished: 2024-05-01T10:00:00.000Z\nAuthor: N/A\nText: Line one\nline two\n\n---\n\nTitle: N/A\nURL: https://two.test/b\nHighlights:\nSecond snippet\n\n---\n\nTitle: no url here"

func TestExaSearch(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.URL.Query().Get("exaApiKey")
		var body struct {
			Method string `json:"method"`
			Params struct {
				Arguments struct {
					Query      string `json:"query"`
					NumResults int    `json:"numResults"`
				} `json:"arguments"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Method != "tools/call" || body.Params.Arguments.Query != "golang" || body.Params.Arguments.NumResults != MaxResults {
			t.Errorf("request %+v", body)
		}
		ans, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{
			"content": []any{map[string]any{"type": "text", "text": exaSample}},
		}})
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message\ndata: "+string(ans)+"\n\n")
	}))
	defer srv.Close()

	e := &Exa{Endpoint: srv.URL}
	res, err := e.Search(context.Background(), "golang")
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "" {
		t.Fatal("sent a key without one")
	}
	if len(res) != 2 || res[0].Title != "First page" || res[0].URL != "https://one.test/a" ||
		res[0].Snippet != "Line one\nline two" || res[0].Published == 0 ||
		res[1].Title != "" || res[1].Snippet != "Second snippet" {
		t.Fatalf("results %+v", res)
	}
	e.Key = func() string { return testKey }
	if _, err := e.Search(context.Background(), "golang"); err != nil || gotKey != testKey {
		t.Fatalf("key %q, %v", gotKey, err)
	}
}

func TestExaErrorsHideKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "key "+testKey+" over quota")
	}))
	e := &Exa{Endpoint: srv.URL, Key: func() string { return testKey }}
	_, err := e.Search(context.Background(), "q")
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 429 || se.RetryAfter != 7*time.Second {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), testKey) || !strings.Contains(err.Error(), "429") {
		t.Fatalf("error text %q", err)
	}
	srv.Close() // now the request cannot connect; the URL with the key must not show
	_, err = e.Search(context.Background(), "q")
	if err == nil || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "exaApiKey") {
		t.Fatalf("transport error %q", err)
	}
}

func TestTavilySearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["query"] != "golang" || body["max_results"] != float64(MaxResults) {
			t.Errorf("request %v", body)
		}
		_, _ = io.WriteString(w, `{"results":[{"title":"T","url":"https://t.test","content":"snip"},{"title":"no url"}]}`)
	}))
	defer srv.Close()

	tv := &Tavily{Endpoint: srv.URL}
	if tv.Ready() {
		t.Fatal("ready without a key")
	}
	if _, err := tv.Search(context.Background(), "golang"); err == nil {
		t.Fatal("searched without a key")
	}
	tv.Key = func() string { return testKey }
	res, err := tv.Search(context.Background(), "golang")
	if err != nil || len(res) != 1 || res[0].Snippet != "snip" || res[0].URL != "https://t.test" {
		t.Fatalf("got %+v %v", res, err)
	}
	tv.Key = func() string { return "wrong-" + testKey }
	_, err = tv.Search(context.Background(), "golang")
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), testKey) {
		t.Fatalf("got %v", err)
	}
}

// TestRotateOverHTTP runs rotate mode against two test servers: the first
// answers 429 with Retry-After, so the second one serves.
func TestRotateOverHTTP(t *testing.T) {
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer busy.Close()
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"results":[{"title":"T","url":"https://t.test","content":"c"}]}`)
	}))
	defer ok.Close()
	now := time.Unix(0, 0)
	s := &Service{
		Backends: []Backend{
			&Exa{Endpoint: busy.URL},
			&Tavily{Endpoint: ok.URL, Key: func() string { return testKey }},
		},
		Configured: func() Selection { return SelectionRotate },
		Pick:       func(int) int { return 0 },
		Now:        func() time.Time { return now },
	}
	id, res, err := s.Search(context.Background(), "s", "q")
	if err != nil || id != "tavily" || len(res) != 1 {
		t.Fatalf("got %s %v %v", id, res, err)
	}
	s.mu.Lock()
	until := s.cooldown["exa"]
	s.mu.Unlock()
	if want := now.Add(120 * time.Second); !until.Equal(want) {
		t.Fatalf("exa rests until %v, want %v", until, want)
	}
}
