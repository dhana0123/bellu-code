package openai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
)

func sse(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		fmt.Fprintf(w, "data: %s\n\n", e)
	}
}

func collect(p provider.Provider, req provider.Request) ([]provider.Part, error) {
	var parts []provider.Part
	for part, err := range p.Stream(context.Background(), req) {
		if err != nil {
			return parts, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func TestStreamRequestAndEvents(t *testing.T) {
	var body map[string]any
	var path, auth, org string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth, org = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("OpenAI-Organization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		sse(w,
			`{"type":"response.created","response":{}}`,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1"}}`,
			`{"type":"response.reasoning_summary_text.delta","item_id":"rs_1","delta":"think"}`,
			`{"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"msg_1"}}`,
			`{"type":"response.output_text.delta","item_id":"msg_1","delta":"Hi"}`,
			`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"read","arguments":""}}`,
			`{"type":"response.function_call_arguments.delta","item_id":"fc_1","delta":"{\"path\":"}`,
			`{"type":"response.function_call_arguments.delta","item_id":"fc_1","delta":"\"a\"}"}`,
			`{"type":"response.function_call_arguments.done","item_id":"fc_1","arguments":"{\"path\":\"a\"}"}`,
			`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"read","arguments":"{\"path\":\"a\"}"}}`,
			`{"type":"response.completed","response":{"output":[],"usage":{"input_tokens":7,"output_tokens":3}}}`)
	}))
	defer srv.Close()

	p := openai.New(openai.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }, Organization: "org"})
	parts, err := collect(p, provider.Request{
		Model:  "gpt-x",
		System: []string{"sys", "more"},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "hello"},
			{Role: provider.RoleAssistant, Text: "ok", ToolCalls: []provider.ToolCall{{ID: "c0", Name: "ls", Arguments: []byte(`{}`)}}},
			{Role: provider.RoleToolResult, ToolCallID: "c0", Text: "files"},
		},
		Tools:   []provider.ToolSpec{{Name: "read", Description: "d"}},
		MaxOut:  100,
		Options: map[string]any{"reasoning_effort": "high"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/responses" || auth != "Bearer k" || org != "org" {
		t.Fatalf("path=%q auth=%q org=%q", path, auth, org)
	}
	if body["instructions"] != "sys\nmore" || body["stream"] != true || body["store"] != false || body["max_output_tokens"] != float64(100) {
		t.Fatalf("body: %v", body)
	}
	if r, _ := body["reasoning"].(map[string]any); r["effort"] != "high" {
		t.Fatalf("reasoning: %v", body["reasoning"])
	}
	in := body["input"].([]any)
	var types []string
	for _, it := range in {
		m := it.(map[string]any)
		types = append(types, fmt.Sprint(m["type"], "/", m["role"]))
	}
	want := []string{"message/user", "message/assistant", "function_call/<nil>", "function_call_output/<nil>"}
	if fmt.Sprint(types) != fmt.Sprint(want) {
		t.Fatalf("input types %v", types)
	}
	tool := body["tools"].([]any)[0].(map[string]any)
	if tool["type"] != "function" || tool["name"] != "read" || tool["strict"] != false {
		t.Fatalf("tool: %v", tool)
	}

	want2 := []provider.Part{
		provider.ReasoningDelta{Text: "think"},
		provider.TextDelta{Text: "Hi"},
		provider.ToolInputStart{ID: "call_1", Name: "read"},
		provider.ToolInputDelta{ID: "call_1", Text: `{"path":`},
		provider.ToolInputDelta{ID: "call_1", Text: `"a"}`},
		provider.ToolCall{ID: "call_1", Name: "read", Arguments: []byte(`{"path":"a"}`)},
		provider.Usage{InputTokens: 7, OutputTokens: 3},
		provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 7, OutputTokens: 3},
	}
	if fmt.Sprintf("%#v", parts) != fmt.Sprintf("%#v", want2) {
		t.Fatalf("parts:\n%#v\nwant:\n%#v", parts, want2)
	}
}

func TestIncompleteLengthAndRecoveredCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"},"output":[]}}`)
	}))
	defer srv.Close()
	parts, err := collect(openai.New(openai.Config{BaseURL: srv.URL}), provider.Request{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := parts[len(parts)-1].(provider.Finish); !ok || f.Reason != provider.FinishLength {
		t.Fatalf("parts: %#v", parts)
	}

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `{"type":"response.completed","response":{"output":[{"type":"function_call","id":"fc","call_id":"c","name":"n","arguments":""}]}}`)
	}))
	defer srv2.Close()
	parts, err = collect(openai.New(openai.Config{BaseURL: srv2.URL}), provider.Request{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if tc, ok := parts[0].(provider.ToolCall); !ok || string(tc.Arguments) != "{}" {
		t.Fatalf("parts: %#v", parts)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		events    []string
		retryable bool
	}{
		{"http 429", 429, nil, true},
		{"http 401", 401, nil, false},
		{"rate limit frame", 200, []string{`{"type":"error","code":"rate_limit_exceeded","message":"slow"}`}, true},
		{"failed frame", 200, []string{`{"type":"response.failed","response":{"error":{"code":"context_length_exceeded","message":"big"}}}`}, false},
		{"dropped", 200, []string{`{"type":"response.output_text.delta","item_id":"m","delta":"x"}`}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if c.status != 200 {
					w.WriteHeader(c.status)
					fmt.Fprint(w, `{"error":{"message":"nope"}}`)
					return
				}
				sse(w, c.events...)
			}))
			defer srv.Close()
			_, err := collect(openai.New(openai.Config{BaseURL: srv.URL}), provider.Request{Model: "m"})
			if err == nil {
				t.Fatal("expected error")
			}
			if provider.IsRetryable(err) != c.retryable {
				t.Fatalf("retryable=%v err=%v", provider.IsRetryable(err), err)
			}
		})
	}
}

func TestCachedInputTokens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `{"type":"response.completed","response":{"output":[],"usage":{"input_tokens":200,"output_tokens":5,"input_tokens_details":{"cached_tokens":150}}}}`)
	}))
	defer srv.Close()
	p := openai.New(openai.Config{BaseURL: srv.URL + "/v1/", APIKey: func() string { return "k" }})
	parts, err := collect(p, provider.Request{Model: "gpt-x", Messages: []provider.Message{{Role: provider.RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.Part{
		provider.Usage{InputTokens: 200, OutputTokens: 5, CacheReadTokens: 150},
		provider.Finish{Reason: provider.FinishStop, InputTokens: 200, OutputTokens: 5, CacheReadTokens: 150},
	}
	if fmt.Sprintf("%#v", parts) != fmt.Sprintf("%#v", want) {
		t.Fatalf("parts:\n%#v\nwant:\n%#v", parts, want)
	}
}
