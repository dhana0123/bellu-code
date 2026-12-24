package bedrock

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

type ev struct {
	kind    string // event type, or exception type
	payload string
	err     bool
}

// serve returns a Bedrock-compatible server that records the request.
func serve(t *testing.T, events []ev, status int, errBody string, gotPath *string, gotBody *map[string]any) *Provider {
	t.Helper()
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotPath != nil {
			*gotPath = r.URL.EscapedPath()
		}
		b, _ := io.ReadAll(r.Body)
		if gotBody != nil {
			_ = json.Unmarshal(b, gotBody)
		}
		if status != 0 && status != 200 {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("x-amzn-ErrorType", "AccessDeniedException")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(errBody))
			return
		}
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		enc := eventstream.NewEncoder()
		for _, e := range events {
			typ := ":event-type"
			msgType := "event"
			if e.err {
				typ, msgType = ":exception-type", "exception"
			}
			err := enc.Encode(w, eventstream.Message{
				Headers: eventstream.Headers{
					{Name: typ, Value: eventstream.StringValue(e.kind)},
					{Name: ":message-type", Value: eventstream.StringValue(msgType)},
					{Name: ":content-type", Value: eventstream.StringValue("application/json")},
				},
				Payload: []byte(e.payload),
			})
			if err != nil {
				t.Error(err)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return New(Config{
		Region:       "us-west-2",
		BaseEndpoint: srv.URL,
		Credentials:  credentials.NewStaticCredentialsProvider("AKID", "SECRET", ""),
		IdleTimeout:  5 * time.Second,
	})
}

func collect(t *testing.T, p *Provider, req provider.Request) ([]provider.Part, error) {
	t.Helper()
	var parts []provider.Part
	for part, err := range p.Stream(context.Background(), req) {
		if err != nil {
			return parts, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func TestStreamTextToolsAndUsage(t *testing.T) {
	var path string
	var body map[string]any
	p := serve(t, []ev{
		{kind: "messageStart", payload: `{"role":"assistant"}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"reasoningContent":{"text":"hmm"}}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":0}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":1,"delta":{"text":"Hel"}}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":1,"delta":{"text":"lo"}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":1}`},
		{kind: "contentBlockStart", payload: `{"contentBlockIndex":2,"start":{"toolUse":{"toolUseId":"tool_1","name":"read"}}}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":2,"delta":{"toolUse":{"input":"{\"path\":"}}}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":2,"delta":{"toolUse":{"input":"\"a.go\"}"}}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":2}`},
		{kind: "messageStop", payload: `{"stopReason":"tool_use"}`},
		{kind: "metadata", payload: `{"usage":{"inputTokens":10,"outputTokens":5,"totalTokens":15,"cacheReadInputTokens":3,"cacheWriteInputTokens":2}}`},
	}, 200, "", &path, &body)

	parts, err := collect(t, p, provider.Request{
		Model:  "anthropic.claude-sonnet-4-5-v1:0",
		System: []string{"be brief", ""},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Text: "hi"},
			{Role: provider.RoleAssistant, Text: "ok", ToolCalls: []provider.ToolCall{
				{ID: "c1", Name: "my.tool", Arguments: []byte(`{"":1,"a":{"":2,"b":3}}`)},
				{ID: "c2", Name: "t2", Arguments: nil},
			}},
			{Role: provider.RoleToolResult, ToolCallID: "c1", Text: "boom", IsError: true},
			{Role: provider.RoleToolResult, ToolCallID: "c2", Text: "fine"},
			{Role: provider.RoleUser, Text: "continue"},
		},
		Tools:  []provider.ToolSpec{{Name: "read", Description: "Read a file", Schema: map[string]any{"type": "object"}}, {Name: "bare"}},
		MaxOut: 2048,
		Options: map[string]any{
			"thinking":        map[string]any{"type": "enabled", "budgetTokens": 5000},
			"requestMetadata": map[string]any{"k": "v"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []provider.Part{
		provider.ReasoningDelta{Text: "hmm"},
		provider.ReasoningEnd{},
		provider.TextDelta{Text: "Hel"},
		provider.TextDelta{Text: "lo"},
		provider.ToolCall{ID: "tool_1", Name: "read", Arguments: []byte(`{"path":"a.go"}`)},
		provider.Usage{InputTokens: 15, OutputTokens: 5, CacheReadTokens: 3, CacheWriteTokens: 2},
		provider.Finish{Reason: provider.FinishToolCalls, InputTokens: 15, OutputTokens: 5, CacheReadTokens: 3, CacheWriteTokens: 2},
	}
	if len(parts) != len(want) {
		t.Fatalf("parts = %#v", parts)
	}
	for i := range want {
		g, _ := json.Marshal(parts[i])
		w, _ := json.Marshal(want[i])
		if string(g) != string(w) {
			t.Errorf("part %d = %s, want %s", i, g, w)
		}
	}

	if path != "/model/anthropic.claude-sonnet-4-5-v1%3A0/converse-stream" {
		t.Errorf("path = %s", path)
	}
	wantBody := `{
	  "system":[{"text":"be brief"},{"cachePoint":{"type":"default"}}],
	  "messages":[
	    {"role":"user","content":[{"text":"hi"}]},
	    {"role":"assistant","content":[
	      {"text":"ok"},
	      {"toolUse":{"toolUseId":"c1","name":"my_tool","input":{"a":{"b":3}}}},
	      {"toolUse":{"toolUseId":"c2","name":"t2","input":{}}}]},
	    {"role":"user","content":[
	      {"toolResult":{"toolUseId":"c1","status":"error","content":[{"text":"boom"}]}},
	      {"toolResult":{"toolUseId":"c2","status":"success","content":[{"text":"fine"}]}},
	      {"text":"continue"},
	      {"cachePoint":{"type":"default"}}]}],
	  "toolConfig":{"tools":[
	    {"toolSpec":{"name":"read","description":"Read a file","inputSchema":{"json":{"type":"object"}}}},
	    {"toolSpec":{"name":"bare","inputSchema":{"json":{"type":"object","properties":{}}}}},
	    {"cachePoint":{"type":"default"}}]},
	  "inferenceConfig":{"maxTokens":2048},
	  "additionalModelRequestFields":{"thinking":{"type":"enabled","budget_tokens":2047}},
	  "requestMetadata":{"k":"v"}
	}`
	var wb map[string]any
	if err := json.Unmarshal([]byte(wantBody), &wb); err != nil {
		t.Fatal(err)
	}
	g, _ := json.Marshal(body)
	w, _ := json.Marshal(wb)
	if string(g) != string(w) {
		t.Errorf("body mismatch\n got: %s\nwant: %s", g, w)
	}
}

func TestStreamEndTurnAndLength(t *testing.T) {
	for stop, want := range map[string]provider.FinishReason{
		"end_turn": provider.FinishStop, "max_tokens": provider.FinishLength, "content_filtered": provider.FinishError,
	} {
		p := serve(t, []ev{
			{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"text":"x"}}`},
			{kind: "messageStop", payload: `{"stopReason":"` + stop + `"}`},
		}, 200, "", nil, nil)
		parts, err := collect(t, p, provider.Request{Model: "m", Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}})
		if err != nil {
			t.Fatal(err)
		}
		if f := parts[len(parts)-1].(provider.Finish); f.Reason != want {
			t.Errorf("%s: reason = %s, want %s", stop, f.Reason, want)
		}
	}
}

func TestStreamErrors(t *testing.T) {
	req := provider.Request{Model: "m", Messages: []provider.Message{{Role: provider.RoleUser, Text: "q"}}}

	p := serve(t, nil, 403, `{"message":"no access"}`, nil, nil)
	_, err := collect(t, p, req)
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindAuth || pe.Status != 403 {
		t.Errorf("403: err = %#v", err)
	}

	p = serve(t, []ev{
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"text":"x"}}`},
		{kind: "throttlingException", payload: `{"message":"slow down"}`, err: true},
	}, 200, "", nil, nil)
	_, err = collect(t, p, req)
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindRateLimit || !pe.Retryable {
		t.Errorf("throttle: err = %#v", err)
	}

	p = serve(t, []ev{{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"text":"x"}}`}}, 200, "", nil, nil)
	_, err = collect(t, p, req)
	if pe, ok := err.(*provider.Error); !ok || pe.Kind != provider.KindDropped {
		t.Errorf("no stop: err = %#v", err)
	}
}

func TestEffortAndBinding(t *testing.T) {
	in, err := New(Config{}).buildInput(provider.Request{
		Model:   "anthropic.claude-opus-5-1-v1:0",
		Options: map[string]any{"effort": "high"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := in.AdditionalModelRequestFields.MarshalSmithyDocument()
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	th, _ := got["thinking"].(map[string]any)
	if th["type"] != "adaptive" || th["block_binding"] == nil || got["anthropic_beta"] == nil || got["output_config"] == nil {
		t.Errorf("fields = %s", raw)
	}

	in, _ = New(Config{}).buildInput(provider.Request{Model: "amazon.nova-2-lite-v1:0", MaxOut: 100, Options: map[string]any{"effort": "high"}})
	if in.InferenceConfig != nil {
		t.Errorf("nova-2 high effort must omit maxTokens")
	}
}

func TestMistralHashShape(t *testing.T) {
	valid := regexp.MustCompile(`^[a-z0-9]{9}$`)
	rapid.Check(t, func(t *rapid.T) {
		id := rapid.String().Draw(t, "id")
		h := mistralHash(id)
		if !valid.MatchString(h) || h != mistralHash(id) {
			t.Fatalf("hash(%q) = %q", id, h)
		}
	})
}

// Signature deltas join by block index, redacted content arrives as base64,
// and each reasoning block ends with ReasoningEnd before later blocks.
// Malformed reasoning deltas are skipped.
func TestStreamReasoningSignatureAndRedacted(t *testing.T) {
	// "AQID" is base64 for bytes 1,2,3; the SDK decodes it and the adapter
	// re-encodes it.
	p := serve(t, []ev{
		{kind: "messageStart", payload: `{"role":"assistant"}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"reasoningContent":{"text":"a"}}}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"reasoningContent":{"signature":"s1"}}}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"reasoningContent":{"signature":""}}}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":0,"delta":{"reasoningContent":{"signature":"s2"}}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":0}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":1,"delta":{"reasoningContent":{"redactedContent":"AQID"}}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":1}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":2,"delta":{"reasoningContent":{"signature":"only"}}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":2}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":3,"delta":{"reasoningContent":{"text":"b"}}}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":3,"delta":{"reasoningContent":{"redactedContent":""}}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":3}`},
		{kind: "contentBlockDelta", payload: `{"contentBlockIndex":4,"delta":{"text":"done"}}`},
		{kind: "contentBlockStop", payload: `{"contentBlockIndex":4}`},
		{kind: "messageStop", payload: `{"stopReason":"end_turn"}`},
	}, 200, "", nil, nil)

	parts, err := collect(t, p, provider.Request{Model: "anthropic.claude-sonnet-4-5-v1:0"})
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.Part{
		provider.ReasoningDelta{Text: "a"},
		provider.ReasoningEnd{Signature: "s1s2"},
		provider.RedactedReasoning{Data: "AQID"},
		provider.ReasoningEnd{Signature: "only"},
		provider.ReasoningDelta{Text: "b"},
		provider.ReasoningEnd{},
		provider.TextDelta{Text: "done"},
		provider.Finish{Reason: provider.FinishStop},
	}
	if len(parts) != len(want) {
		t.Fatalf("parts = %#v", parts)
	}
	for i := range want {
		if fmt.Sprintf("%T%#v", parts[i], parts[i]) != fmt.Sprintf("%T%#v", want[i], want[i]) {
			t.Errorf("part %d = %#v, want %#v", i, parts[i], want[i])
		}
	}
}

func TestCacheTTLEligibility(t *testing.T) {
	cases := []struct {
		model          string
		wantTTL        string
		wantOK, wantSC bool
	}{
		{"anthropic.claude-sonnet-4-5-v1:0", "1h", true, true},
		{"us.anthropic.claude-opus-4-6-v1", "1h", true, true},
		{"anthropic.claude-sonnet-4-20250514-v1:0", "", false, true},
		{"eu.anthropic.claude-3-7-sonnet-20250219-v1:0", "", false, true},
		{"anthropic.claude-3-haiku-20240307-v1:0", "1h", true, false},
		{"amazon.nova-2-lite-v1:0", "1h", true, false},
	}
	for _, c := range cases {
		ttl, ok, sc := CacheTTL(c.model)
		if ttl != c.wantTTL || ok != c.wantOK || sc != c.wantSC {
			t.Errorf("%s: got (%q,%v,%v)", c.model, ttl, ok, sc)
		}
	}
}

func TestCachePointFor(t *testing.T) {
	pt, ok := cachePointFor("anthropic.claude-sonnet-4-5-v1:0", provider.CachePlan{TTL: "1h"})
	if !ok || pt.Ttl != "1h" {
		t.Fatalf("eligible: %+v %v", pt, ok)
	}
	pt, ok = cachePointFor("anthropic.claude-sonnet-4-20250514-v1:0", provider.CachePlan{TTL: "1h"})
	if !ok || pt.Ttl != "" {
		t.Fatalf("ineligible: %+v %v", pt, ok)
	}
	pt, ok = cachePointFor("anthropic.claude-sonnet-4-20250514-v1:0", provider.CachePlan{TTL: "5m"})
	if !ok || pt.Ttl != "5m" {
		t.Fatalf("5m: %+v %v", pt, ok)
	}
	if _, ok = cachePointFor("amazon.nova-2-lite-v1:0", provider.CachePlan{}); ok {
		t.Fatal("unsupported model got a cache point")
	}
}
