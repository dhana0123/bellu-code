package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/anthropic"
	"github.com/dhana0123/bellu-code/internal/core/provider/google"
	"github.com/dhana0123/bellu-code/internal/core/provider/openai"
	"github.com/dhana0123/bellu-code/internal/core/provider/openaicompat"
)

func startFake(t *testing.T) *FakeProvider {
	t.Helper()
	f := NewFakeProvider()
	if err := f.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

// scriptRequest is a request that already holds n tool results.
func scriptRequest(n int, tools bool) provider.Request {
	req := provider.Request{Model: "fake-model", MaxOut: 1000,
		Messages: []provider.Message{{Role: provider.RoleUser, Text: Prompt}}}
	if tools {
		req.Tools = []provider.ToolSpec{{Name: "read", Description: "read a file",
			Schema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}}}}
	}
	for i := 0; i < n; i++ {
		id := "call_" + string(rune('a'+i))
		req.Messages = append(req.Messages,
			provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: id, Name: "read", Arguments: []byte(`{"path":"x.txt"}`)}}},
			provider.Message{Role: provider.RoleToolResult, ToolCallID: id, Text: "contents"})
	}
	return req
}

type collected struct {
	text, reasoning string
	signature       bool
	calls           []provider.ToolCall
	finish          provider.Finish
}

func collect(t *testing.T, p provider.Provider, req provider.Request) collected {
	t.Helper()
	var c collected
	finishes := 0
	for part, err := range p.Stream(context.Background(), req) {
		if err != nil {
			t.Fatalf("%s: %v", p.ID(), err)
		}
		switch v := part.(type) {
		case provider.TextDelta:
			c.text += v.Text
		case provider.ReasoningDelta:
			c.reasoning += v.Text
		case provider.ReasoningEnd:
			c.signature = c.signature || v.Signature != ""
		case provider.ToolCall:
			c.calls = append(c.calls, v)
		case provider.Finish:
			finishes++
			c.finish = v
		}
	}
	if finishes != 1 {
		t.Fatalf("%s: %d finish parts, want 1", p.ID(), finishes)
	}
	return c
}

func TestFakeStreamsParseWithBelluAdapters(t *testing.T) {
	f := startFake(t)
	key := func() string { return FakeKey }
	type adapter struct {
		name string
		p    provider.Provider
		// signed: the protocol carries a reasoning signature the adapter reports.
		signed bool
	}
	adapters := []adapter{
		{"anthropic", anthropic.New(anthropic.Config{BaseURL: f.Target("anthropic"), APIKey: key}), true},
		{"openai", openai.New(openai.Config{BaseURL: f.Target("openai"), APIKey: key}), false},
		{"deepseek", openaicompat.New(openaicompat.Config{ID: "deepseek", BaseURL: f.Target("deepseek"), APIKey: key}), false},
		{"groq", openaicompat.New(openaicompat.Config{ID: "groq", BaseURL: f.Target("groq"), APIKey: key}), false},
		{"openrouter", openaicompat.New(openaicompat.Config{ID: "openrouter", BaseURL: f.Target("openrouter"), APIKey: key}), false},
		{"google", google.New(google.Config{BaseURL: f.Target("google"), APIKey: key}), false},
	}
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			c := collect(t, a.p, scriptRequest(0, true))
			if c.reasoning == "" || len(c.calls) != 1 || c.finish.Reason != provider.FinishToolCalls {
				t.Fatalf("step 1: %+v", c)
			}
			if c.calls[0].Name != "read" || !strings.Contains(string(c.calls[0].Arguments), "hello.txt") || c.calls[0].ID == "" {
				t.Fatalf("step 1 call: %+v", c.calls[0])
			}
			if a.signed && !c.signature {
				t.Fatal("step 1: no reasoning signature")
			}

			c = collect(t, a.p, scriptRequest(1, true))
			if c.text == "" || len(c.calls) != 1 || !strings.Contains(string(c.calls[0].Arguments), "world.txt") ||
				c.finish.Reason != provider.FinishToolCalls {
				t.Fatalf("step 2: %+v", c)
			}

			c = collect(t, a.p, scriptRequest(2, true))
			if c.text != "done" || len(c.calls) != 0 || c.finish.Reason != provider.FinishStop {
				t.Fatalf("step 3: %+v", c)
			}

			c = collect(t, a.p, scriptRequest(0, false)) // helper request without tools
			if c.text == "" || len(c.calls) != 0 || c.finish.Reason != provider.FinishStop {
				t.Fatalf("helper: %+v", c)
			}
		})
	}
}

func TestFakeResponsesGetIsGraceful(t *testing.T) {
	f := startFake(t)
	resp, err := http.Get(f.Target("openai") + "/responses")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "POST" {
		t.Fatalf("GET /responses = %d allow %q", resp.StatusCode, resp.Header.Get("Allow"))
	}
}

func TestFakeTargetKeepsRealPath(t *testing.T) {
	f := startFake(t)
	for prov, suffix := range map[string]string{"openai": "/openai/v1", "google": "/google/v1beta", "deepseek": "/deepseek", "groq": "/groq/openai/v1"} {
		if got := strings.TrimPrefix(f.Target(prov), f.URL()); got != suffix {
			t.Errorf("Target(%s) path = %q, want %q", prov, got, suffix)
		}
	}
}

func TestFakeModeHeaderAndEnvUntouched(t *testing.T) {
	for _, n := range KeyEnvNames {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
	var out, errb bytes.Buffer
	code := run([]string{"--fake", "--bun", "/nonexistent/bun", "--cases", "openai/gpt-5.4"}, &out, &errb, os.Getenv)
	if code != ExitFailure { // preflight fails without bun, after the key skip was bypassed
		t.Fatalf("exit %d, stderr %s", code, errb.String())
	}
	if !strings.Contains(out.String(), FakeModeHeader) {
		t.Fatalf("header missing: %q", out.String())
	}
	if strings.Contains(out.String(), NoKeysLine) {
		t.Fatal("no-keys skip not bypassed")
	}
	for _, n := range KeyEnvNames {
		if os.Getenv(n) != "" {
			t.Fatalf("%s exported to the parent env", n)
		}
	}
}
