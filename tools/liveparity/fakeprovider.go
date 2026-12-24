package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// FakeKey is the key both sides get in --fake mode. The fake server accepts any key.
const FakeKey = "fake-key-for-parity"

// FakeModeHeader is printed at the top of a --fake report.
const FakeModeHeader = "fake provider (request-shape parity only)"

// FakeProvider is a local server that speaks the Anthropic Messages, OpenAI
// Responses, OpenAI Chat Completions (DeepSeek, Groq, OpenRouter) and Gemini
// generateContent protocols with a scripted answer, so the harness runs
// without provider keys. Which protocol a request uses is read from its path,
// and which provider it stands in for from the first path segment
// (/<provider>/...), see Target.
//
// The script step comes from the request itself, not from a counter, because
// OpenCode sends helper requests (titles) between the main ones:
//
//	requests without tools           short plain text
//	0 tool results in the request    reasoning, then read hello.txt
//	1 tool result                    text, then read world.txt
//	2 or more tool results           text "done", stop
type FakeProvider struct {
	srv *http.Server
	ln  net.Listener
	seq atomic.Uint64
}

// NewFakeProvider returns an unstarted fake provider.
func NewFakeProvider() *FakeProvider { return &FakeProvider{} }

// Start listens on a free loopback port.
func (f *FakeProvider) Start() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	f.ln = ln
	f.srv = &http.Server{Handler: f, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = f.srv.Serve(ln) }()
	return nil
}

// Close stops the server.
func (f *FakeProvider) Close() {
	if f.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = f.srv.Shutdown(ctx)
		_ = f.srv.Close()
	}
}

// URL is the server root, for example http://127.0.0.1:PORT.
func (f *FakeProvider) URL() string { return "http://" + f.ln.Addr().String() }

// Target is the base URL the proxy forwards to for provider: the fake root,
// the provider id, then the path of the real base URL (so /v1 stays /v1).
func (f *FakeProvider) Target(provider string) string {
	real := ""
	if info, ok := Providers[provider]; ok {
		if u, err := url.Parse(info.Target); err == nil {
			real = strings.TrimRight(u.Path, "/")
		}
	}
	return f.URL() + "/" + provider + real
}

// ---- script ----

// scriptStep is what one response contains.
type scriptStep struct {
	Reasoning string
	Text      string
	ToolPath  string // file for the read call; empty means no tool call
}

func (s scriptStep) args() string {
	b, _ := json.Marshal(map[string]string{"path": s.ToolPath})
	return string(b)
}

// stepFor picks the response from the number of tool results in the request.
func stepFor(toolResults int, hasTools bool) scriptStep {
	switch {
	case !hasTools:
		return scriptStep{Text: "Reading two files"}
	case toolResults == 0:
		return scriptStep{Reasoning: "I need to read hello.txt first.", ToolPath: "hello.txt"}
	case toolResults == 1:
		return scriptStep{Text: "Now the second file.", ToolPath: "world.txt"}
	}
	return scriptStep{Text: "done"}
}

type protocol int

const (
	protoNone protocol = iota
	protoAnthropic
	protoResponses
	protoChat
	protoGemini
)

func detect(path string) protocol {
	switch {
	case strings.HasSuffix(path, "/messages"):
		return protoAnthropic
	case strings.HasSuffix(path, "/responses"):
		return protoResponses
	case strings.HasSuffix(path, "/chat/completions"):
		return protoChat
	case strings.Contains(path, ":streamGenerateContent"), strings.Contains(path, ":generateContent"):
		return protoGemini
	}
	return protoNone
}

// ---- request inspection ----

func asSlice(v any) []any        { s, _ := v.([]any); return s }
func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

// inspect counts the tool results in the request and whether it offers tools.
func inspect(p protocol, body map[string]any) (toolResults int, hasTools bool) {
	tools := asSlice(body["tools"])
	switch p {
	case protoAnthropic:
		hasTools = len(tools) > 0
		for _, m := range asSlice(body["messages"]) {
			for _, c := range asSlice(asMap(m)["content"]) {
				if asMap(c)["type"] == "tool_result" {
					toolResults++
				}
			}
		}
	case protoResponses:
		hasTools = len(tools) > 0
		for _, it := range asSlice(body["input"]) {
			if t, _ := asMap(it)["type"].(string); strings.HasSuffix(t, "_call_output") {
				toolResults++
			}
		}
	case protoChat:
		hasTools = len(tools) > 0
		for _, m := range asSlice(body["messages"]) {
			if asMap(m)["role"] == "tool" {
				toolResults++
			}
		}
	case protoGemini:
		for _, t := range tools {
			if len(asSlice(asMap(t)["functionDeclarations"])) > 0 {
				hasTools = true
			}
		}
		for _, c := range asSlice(body["contents"]) {
			for _, pt := range asSlice(asMap(c)["parts"]) {
				if asMap(pt)["functionResponse"] != nil {
					toolResults++
				}
			}
		}
	}
	return
}

// ---- server ----

func (f *FakeProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	trim := strings.TrimPrefix(r.URL.Path, "/")
	prov, rest, _ := strings.Cut(trim, "/")
	rest = "/" + rest
	p := detect(rest)
	if p == protoNone {
		f.other(w, r, rest)
		return
	}
	if r.Method != http.MethodPost {
		// The Responses API is also probed with GET (and upgrade headers).
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": map[string]any{
			"message": "method not allowed", "type": "invalid_request_error", "code": "method_not_allowed"}})
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		body = map[string]any{}
	}
	n, hasTools := inspect(p, body)
	st := stepFor(n, hasTools)
	model, _ := body["model"].(string)
	if model == "" { // Gemini carries the model in the path
		if _, after, ok := strings.Cut(rest, "/models/"); ok {
			model, _, _ = strings.Cut(after, ":")
		}
	}
	stream := true
	switch p {
	case protoGemini:
		stream = strings.Contains(rest, ":streamGenerateContent")
	default:
		if b, ok := body["stream"].(bool); ok {
			stream = b
		}
	}
	w.Header().Set("X-Request-Id", f.id("req_", 12))
	if !stream {
		f.plain(w, p, model, st)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	e := &sseOut{w: w}
	e.fl, _ = w.(http.Flusher)
	switch p {
	case protoAnthropic:
		f.anthropic(e, model, st)
	case protoResponses:
		f.responses(e, model, st)
	case protoChat:
		f.chat(e, prov, model, st)
	case protoGemini:
		f.gemini(e, st)
	}
}

// other answers non-generation calls (model lists and the like).
func (f *FakeProvider) other(w http.ResponseWriter, r *http.Request, rest string) {
	if r.Method == http.MethodGet && (strings.HasSuffix(rest, "/models") || strings.Contains(rest, "/models?")) {
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": []any{}, "models": []any{}})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{
		"message": "fake provider: no route " + r.Method + " " + rest, "type": "not_found_error"}})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// id builds a realistic opaque id: prefix plus n lowercase hex digits.
func (f *FakeProvider) id(prefix string, n int) string {
	return fmt.Sprintf("%s%0*x", prefix, n, f.seq.Add(1)*0x9e3779b1)
}

type sseOut struct {
	w  io.Writer
	fl http.Flusher
}

// event writes one SSE event; name may be empty.
func (e *sseOut) event(name string, v any) {
	b, _ := json.Marshal(v)
	if name != "" {
		fmt.Fprintf(e.w, "event: %s\n", name)
	}
	fmt.Fprintf(e.w, "data: %s\n\n", b)
	e.flush()
}

func (e *sseOut) raw(s string) {
	_, _ = io.WriteString(e.w, s)
	e.flush()
}

func (e *sseOut) flush() {
	if e.fl != nil {
		e.fl.Flush()
	}
}

// split cuts s into two parts so arguments stream in more than one delta.
func split(s string) (string, string) {
	i := len(s) / 2
	return s[:i], s[i:]
}

// signature is a stand-in for a provider's opaque reasoning signature.
func signature(seed string) string {
	return "EqQBCkYIBxgCKkB" + strings.Repeat("Zm9v", 8) + seed + "=="
}

// ---- non-stream ----

// plain answers a stream:false request with the step's text only.
func (f *FakeProvider) plain(w http.ResponseWriter, p protocol, model string, st scriptStep) {
	text := st.Text
	if text == "" {
		text = "done"
	}
	switch p {
	case protoAnthropic:
		writeJSON(w, 200, map[string]any{"id": f.id("msg_", 24), "type": "message", "role": "assistant", "model": model,
			"content":     []any{map[string]any{"type": "text", "text": text}},
			"stop_reason": "end_turn", "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": 12, "output_tokens": 4}})
	case protoResponses:
		writeJSON(w, 200, f.responseObj(model, "completed", []any{f.messageItem("completed", text)}))
	case protoChat:
		writeJSON(w, 200, map[string]any{"id": f.id("chatcmpl-", 24), "object": "chat.completion", "created": time.Now().Unix(), "model": model,
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop",
				"message": map[string]any{"role": "assistant", "content": text}}},
			"usage": map[string]any{"prompt_tokens": 12, "completion_tokens": 4, "total_tokens": 16}})
	case protoGemini:
		writeJSON(w, 200, map[string]any{
			"candidates": []any{map[string]any{"index": 0, "finishReason": "STOP",
				"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": text}}}}},
			"usageMetadata": map[string]any{"promptTokenCount": 12, "candidatesTokenCount": 4, "totalTokenCount": 16},
			"modelVersion":  model})
	}
}

// ---- Anthropic Messages ----

func (f *FakeProvider) anthropic(e *sseOut, model string, st scriptStep) {
	e.event("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": f.id("msg_", 24), "type": "message", "role": "assistant", "model": model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 120, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 1},
	}})
	idx := 0
	block := func(start map[string]any, deltas ...map[string]any) {
		e.event("content_block_start", map[string]any{"type": "content_block_start", "index": idx, "content_block": start})
		for _, d := range deltas {
			e.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": idx, "delta": d})
		}
		e.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": idx})
		idx++
	}
	if st.Reasoning != "" {
		a, b := split(st.Reasoning)
		block(map[string]any{"type": "thinking", "thinking": "", "signature": ""},
			map[string]any{"type": "thinking_delta", "thinking": a},
			map[string]any{"type": "thinking_delta", "thinking": b},
			map[string]any{"type": "signature_delta", "signature": signature("a")})
	}
	if st.Text != "" {
		a, b := split(st.Text)
		block(map[string]any{"type": "text", "text": ""},
			map[string]any{"type": "text_delta", "text": a},
			map[string]any{"type": "text_delta", "text": b})
	}
	stop := "end_turn"
	if st.ToolPath != "" {
		a, b := split(st.args())
		block(map[string]any{"type": "tool_use", "id": f.id("toolu_", 24), "name": "read", "input": map[string]any{}},
			map[string]any{"type": "input_json_delta", "partial_json": ""},
			map[string]any{"type": "input_json_delta", "partial_json": a},
			map[string]any{"type": "input_json_delta", "partial_json": b})
		stop = "tool_use"
	}
	e.event("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": 24}})
	e.event("message_stop", map[string]any{"type": "message_stop"})
}

// ---- OpenAI Responses ----

func (f *FakeProvider) messageItem(status, text string) map[string]any {
	return map[string]any{"id": f.id("msg_", 48), "type": "message", "status": status, "role": "assistant",
		"content": []any{map[string]any{"type": "output_text", "annotations": []any{}, "logprobs": []any{}, "text": text}}}
}

func (f *FakeProvider) responseObj(model, status string, output []any) map[string]any {
	return map[string]any{"id": f.id("resp_", 48), "object": "response", "created_at": time.Now().Unix(),
		"status": status, "model": model, "output": output, "parallel_tool_calls": true, "store": false,
		"usage": map[string]any{"input_tokens": 120, "input_tokens_details": map[string]any{"cached_tokens": 0},
			"output_tokens": 24, "output_tokens_details": map[string]any{"reasoning_tokens": 8}, "total_tokens": 144}}
}

func (f *FakeProvider) responses(e *sseOut, model string, st scriptStep) {
	seq := 0
	ev := func(typ string, m map[string]any) {
		m["type"] = typ
		m["sequence_number"] = seq
		seq++
		e.event(typ, m)
	}
	respID := f.id("resp_", 48)
	base := func(status string, output []any) map[string]any {
		o := f.responseObj(model, status, output)
		o["id"] = respID
		if status != "completed" {
			delete(o, "usage")
		}
		return o
	}
	ev("response.created", map[string]any{"response": base("in_progress", []any{})})
	ev("response.in_progress", map[string]any{"response": base("in_progress", []any{})})
	var output []any
	oi := 0
	if st.Reasoning != "" {
		rid := f.id("rs_", 48)
		enc := "gAAAAABp" + strings.Repeat("Zm9vYmFy", 10) + "=="
		item := func(status string, summary []any) map[string]any {
			return map[string]any{"id": rid, "type": "reasoning", "summary": summary, "encrypted_content": enc}
		}
		ev("response.output_item.added", map[string]any{"output_index": oi, "item": map[string]any{"id": rid, "type": "reasoning", "summary": []any{}, "encrypted_content": enc}})
		ev("response.reasoning_summary_part.added", map[string]any{"item_id": rid, "output_index": oi, "summary_index": 0, "part": map[string]any{"type": "summary_text", "text": ""}})
		a, b := split(st.Reasoning)
		ev("response.reasoning_summary_text.delta", map[string]any{"item_id": rid, "output_index": oi, "summary_index": 0, "delta": a})
		ev("response.reasoning_summary_text.delta", map[string]any{"item_id": rid, "output_index": oi, "summary_index": 0, "delta": b})
		ev("response.reasoning_summary_text.done", map[string]any{"item_id": rid, "output_index": oi, "summary_index": 0, "text": st.Reasoning})
		part := map[string]any{"type": "summary_text", "text": st.Reasoning}
		ev("response.reasoning_summary_part.done", map[string]any{"item_id": rid, "output_index": oi, "summary_index": 0, "part": part})
		done := item("completed", []any{part})
		ev("response.output_item.done", map[string]any{"output_index": oi, "item": done})
		output = append(output, done)
		oi++
	}
	if st.Text != "" {
		mid := f.id("msg_", 48)
		a, b := split(st.Text)
		empty := map[string]any{"type": "output_text", "annotations": []any{}, "logprobs": []any{}, "text": ""}
		ev("response.output_item.added", map[string]any{"output_index": oi, "item": map[string]any{"id": mid, "type": "message", "status": "in_progress", "role": "assistant", "content": []any{}}})
		ev("response.content_part.added", map[string]any{"item_id": mid, "output_index": oi, "content_index": 0, "part": empty})
		ev("response.output_text.delta", map[string]any{"item_id": mid, "output_index": oi, "content_index": 0, "delta": a, "logprobs": []any{}})
		ev("response.output_text.delta", map[string]any{"item_id": mid, "output_index": oi, "content_index": 0, "delta": b, "logprobs": []any{}})
		ev("response.output_text.done", map[string]any{"item_id": mid, "output_index": oi, "content_index": 0, "text": st.Text, "logprobs": []any{}})
		full := map[string]any{"type": "output_text", "annotations": []any{}, "logprobs": []any{}, "text": st.Text}
		ev("response.content_part.done", map[string]any{"item_id": mid, "output_index": oi, "content_index": 0, "part": full})
		item := map[string]any{"id": mid, "type": "message", "status": "completed", "role": "assistant", "content": []any{full}}
		ev("response.output_item.done", map[string]any{"output_index": oi, "item": item})
		output = append(output, item)
		oi++
	}
	if st.ToolPath != "" {
		fid, cid := f.id("fc_", 48), f.id("call_", 24)
		args := st.args()
		ev("response.output_item.added", map[string]any{"output_index": oi, "item": map[string]any{
			"id": fid, "type": "function_call", "status": "in_progress", "arguments": "", "call_id": cid, "name": "read"}})
		a, b := split(args)
		ev("response.function_call_arguments.delta", map[string]any{"item_id": fid, "output_index": oi, "delta": a})
		ev("response.function_call_arguments.delta", map[string]any{"item_id": fid, "output_index": oi, "delta": b})
		ev("response.function_call_arguments.done", map[string]any{"item_id": fid, "output_index": oi, "arguments": args, "name": "read"})
		item := map[string]any{"id": fid, "type": "function_call", "status": "completed", "arguments": args, "call_id": cid, "name": "read"}
		ev("response.output_item.done", map[string]any{"output_index": oi, "item": item})
		output = append(output, item)
	}
	ev("response.completed", map[string]any{"response": base("completed", output)})
}

// ---- OpenAI Chat Completions ----

// reasoningField is the delta field a provider streams reasoning in.
func reasoningField(prov string) string {
	switch prov {
	case "openrouter", "groq":
		return "reasoning"
	}
	return "reasoning_content"
}

func (f *FakeProvider) chat(e *sseOut, prov, model string, st scriptStep) {
	id := f.id("chatcmpl-", 24)
	created := time.Now().Unix()
	chunk := func(delta map[string]any, finish any) {
		e.event("", map[string]any{"id": id, "object": "chat.completion.chunk", "created": created, "model": model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
	}
	chunk(map[string]any{"role": "assistant", "content": ""}, nil)
	if st.Reasoning != "" {
		a, b := split(st.Reasoning)
		chunk(map[string]any{reasoningField(prov): a}, nil)
		chunk(map[string]any{reasoningField(prov): b}, nil)
	}
	if st.Text != "" {
		a, b := split(st.Text)
		chunk(map[string]any{"content": a}, nil)
		chunk(map[string]any{"content": b}, nil)
	}
	finish := "stop"
	if st.ToolPath != "" {
		a, b := split(st.args())
		chunk(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": f.id("call_", 24), "type": "function",
			"function": map[string]any{"name": "read", "arguments": ""}}}}, nil)
		for _, part := range []string{a, b} {
			chunk(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": part}}}}, nil)
		}
		finish = "tool_calls"
	}
	chunk(map[string]any{}, finish)
	e.event("", map[string]any{"id": id, "object": "chat.completion.chunk", "created": created, "model": model, "choices": []any{},
		"usage": map[string]any{"prompt_tokens": 120, "completion_tokens": 24, "total_tokens": 144,
			"prompt_tokens_details": map[string]any{"cached_tokens": 0}}})
	e.raw("data: [DONE]\n\n")
}

// ---- Gemini ----

func (f *FakeProvider) gemini(e *sseOut, st scriptStep) {
	chunk := func(parts []any, finish string, usage map[string]any) {
		cand := map[string]any{"index": 0, "content": map[string]any{"role": "model", "parts": parts}}
		if finish != "" {
			cand["finishReason"] = finish
		}
		m := map[string]any{"candidates": []any{cand}, "modelVersion": "fake", "responseId": f.id("", 22)}
		if usage != nil {
			m["usageMetadata"] = usage
		}
		b, _ := json.Marshal(m)
		e.raw("data: " + string(b) + "\r\n\r\n")
	}
	usage := map[string]any{"promptTokenCount": 120, "candidatesTokenCount": 16, "totalTokenCount": 144}
	if st.Reasoning != "" {
		usage["thoughtsTokenCount"] = 8
		chunk([]any{map[string]any{"text": st.Reasoning, "thought": true}}, "", nil)
	}
	var parts []any
	if st.Text != "" {
		parts = append(parts, map[string]any{"text": st.Text})
	}
	if st.ToolPath != "" {
		var args map[string]any
		_ = json.Unmarshal([]byte(st.args()), &args)
		parts = append(parts, map[string]any{"functionCall": map[string]any{"name": "read", "args": args},
			"thoughtSignature": signature("g")})
	}
	if st.Text != "" && st.ToolPath != "" { // text arrives in its own chunk first
		chunk(parts[:1], "", nil)
		parts = parts[1:]
	}
	chunk(parts, "STOP", usage)
}
