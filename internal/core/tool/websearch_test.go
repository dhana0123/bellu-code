package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/websearch"
)

type searchFunc func(ctx context.Context, session, q string) (string, []websearch.Result, error)

func (f searchFunc) Search(ctx context.Context, session, q string) (string, []websearch.Result, error) {
	return f(ctx, session, q)
}

func TestWebSearchTool(t *testing.T) {
	in := json.RawMessage(`{"query":"go 1.24 release"}`)
	var gotSession, gotQuery string
	ws := NewWebSearch(searchFunc(func(_ context.Context, s, q string) (string, []websearch.Result, error) {
		gotSession, gotQuery = s, q
		return "exa", []websearch.Result{
			{Title: "Go 1.24", URL: "https://go.dev/doc/go1.24", Snippet: "Release notes", Published: time.Date(2025, 2, 11, 0, 0, 0, 0, time.UTC).UnixMilli()},
			{URL: "https://example.test"},
		}, nil
	}))
	tg, err := ws.Target(in)
	if err != nil || tg.Kind != TargetQuery || tg.Value != "go 1.24 release" {
		t.Fatalf("target %+v %v", tg, err)
	}
	res, err := Invoke(context.Background(), ws, Call{SessionID: "ses_1", Input: in})
	if err != nil || res.IsError {
		t.Fatalf("%+v %v", res, err)
	}
	if gotSession != "ses_1" || gotQuery != "go 1.24 release" {
		t.Fatalf("searched %q for %q", gotQuery, gotSession)
	}
	want := "## [Go 1.24](https://go.dev/doc/go1.24)\nPublished: 2025-02-11\n\nRelease notes\n\n## [https://example.test](https://example.test)"
	if res.Text != want {
		t.Fatalf("text:\n%s", res.Text)
	}
	if res.Metadata["backend"] != "exa" || res.Metadata["results"] != 2 {
		t.Fatalf("metadata %v", res.Metadata)
	}
	if res, _ := Invoke(context.Background(), ws, Call{Input: json.RawMessage(`{"query":""}`)}); !res.IsError {
		t.Fatal("empty query accepted")
	}
}

func TestWebSearchToolErrors(t *testing.T) {
	in := json.RawMessage(`{"query":"q"}`)
	for err, want := range map[error]string{
		websearch.ErrDisabled:  "Web search is disabled",
		websearch.ErrCancelled: "Web search cancelled",
		&websearch.StatusError{Backend: "Tavily", Status: 502}: `Web search for "q" failed: Tavily search failed (HTTP 502)`,
	} {
		ws := NewWebSearch(searchFunc(func(context.Context, string, string) (string, []websearch.Result, error) {
			return "", nil, err
		}))
		res, rerr := Invoke(context.Background(), ws, Call{Input: in})
		if rerr != nil || !res.IsError || res.Text != want {
			t.Errorf("%v: got %+v %v", err, res, rerr)
		}
	}
	res, _ := Invoke(context.Background(), NewWebSearch(nil), Call{Input: in})
	if !res.IsError {
		t.Fatal("nil searcher did not fail")
	}
	empty := NewWebSearch(searchFunc(func(context.Context, string, string) (string, []websearch.Result, error) {
		return "exa", nil, nil
	}))
	if res, _ := Invoke(context.Background(), empty, Call{Input: in}); res.IsError || !strings.Contains(res.Text, "found nothing") {
		t.Fatalf("no results: %+v", res)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	aborted := NewWebSearch(searchFunc(func(ctx context.Context, _, _ string) (string, []websearch.Result, error) {
		return "", nil, ctx.Err()
	}))
	if _, err := Invoke(ctx, aborted, Call{Input: in}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}
