// Package openaicompat streams chat completions over SSE from any server that
// speaks the OpenAI-compatible wire format. The bellu and openrouter
// providers are presets of this adapter.
package openaicompat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

// ID is the provider id of the generic adapter.
const ID = "openai-compatible"

// Config configures one adapter instance.
type Config struct {
	ID          string            // provider id; defaults to ID
	BaseURL     string            // for example https://host/v1; "/chat/completions" is appended
	APIKey      func() string     // optional; called per request; empty means no Authorization header
	RequireKey  bool              // NeedsCredentials result
	Headers     map[string]string // extra request headers
	Options     map[string]any    // extra top-level body fields (for example reasoning_effort)
	IdleTimeout time.Duration     // 0 uses provider.DefaultStreamIdleTimeout
	Client      *http.Client      // optional; defaults to a client without an overall timeout
}

// Provider is an OpenAI-compatible chat completions provider.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New returns a provider for cfg.
func New(cfg Config) *Provider {
	if cfg.ID == "" {
		cfg.ID = ID
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = provider.DefaultStreamIdleTimeout
	}
	c := cfg.Client
	if c == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout = cfg.IdleTimeout
		c = &http.Client{Transport: tr}
	}
	return &Provider{cfg: cfg, client: c}
}

func (p *Provider) ID() string             { return p.cfg.ID }
func (p *Provider) NeedsCredentials() bool { return p.cfg.RequireKey }

// Endpoint returns the chat completions URL.
func (p *Provider) Endpoint() string {
	return strings.TrimRight(p.cfg.BaseURL, "/") + "/chat/completions"
}

// Stream sends req and yields parts in arrival order, ending with one Finish.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		p.stream(ctx, req, yield)
	}
}

func (p *Provider) fail(req provider.Request, err error) error {
	return provider.FromTransport(p.cfg.ID, req.Model, err)
}

func (p *Provider) stream(ctx context.Context, req provider.Request, yield func(provider.Part, error) bool) {
	body, err := json.Marshal(p.buildBody(req))
	if err != nil {
		yield(nil, provider.NewError(p.cfg.ID, req.Model, 0, provider.KindInvalidRequest, err.Error()))
		return
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint(), bytes.NewReader(body))
	if err != nil {
		yield(nil, provider.NewError(p.cfg.ID, req.Model, 0, provider.KindInvalidRequest, err.Error()))
		return
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	for k, v := range p.cfg.Headers {
		hr.Header.Set(k, v)
	}
	if p.cfg.APIKey != nil {
		if key := p.cfg.APIKey(); key != "" {
			hr.Header.Set("Authorization", "Bearer "+key)
		}
	}
	resp, err := p.client.Do(hr)
	if err != nil {
		yield(nil, p.transportErr(ctx, req, err))
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		yield(nil, provider.FromStatus(p.cfg.ID, req.Model, resp.StatusCode, errorMessage(raw)))
		return
	}
	rc := provider.NewIdleReader(resp.Body, p.cfg.IdleTimeout, p.cfg.ID, req.Model)
	defer rc.Close()
	p.parse(ctx, req, rc, yield)
}

func (p *Provider) transportErr(ctx context.Context, req provider.Request, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return provider.NewError(p.cfg.ID, req.Model, 0, provider.KindTimeout, err.Error())
	}
	return p.fail(req, err)
}

func errorMessage(raw []byte) string {
	var e struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && len(e.Error) > 0 {
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(e.Error, &obj) == nil && obj.Message != "" {
			return obj.Message
		}
		var s string
		if json.Unmarshal(e.Error, &s) == nil && s != "" {
			return s
		}
	}
	return strings.TrimSpace(string(raw))
}

// ---- request ----

type wireMessage struct {
	Role       string         `json:"role"`
	Content    any            `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type wireToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (p *Provider) buildBody(req provider.Request) map[string]any {
	body := map[string]any{}
	for k, v := range p.cfg.Options {
		body[k] = v
	}
	for k, v := range req.Options {
		body[k] = v
	}
	msgs := make([]wireMessage, 0, len(req.System)+len(req.Messages))
	for _, s := range req.System {
		if s != "" {
			msgs = append(msgs, wireMessage{Role: "system", Content: s})
		}
	}
	for _, m := range req.Messages {
		switch m.Role {
		case provider.RoleAssistant:
			wm := wireMessage{Role: "assistant"}
			if m.Text != "" || len(m.ToolCalls) == 0 {
				wm.Content = m.Text
			}
			for _, tc := range m.ToolCalls {
				w := wireToolCall{ID: tc.ID, Type: "function"}
				w.Function.Name = tc.Name
				w.Function.Arguments = string(tc.Arguments)
				if w.Function.Arguments == "" {
					w.Function.Arguments = "{}"
				}
				wm.ToolCalls = append(wm.ToolCalls, w)
			}
			msgs = append(msgs, wm)
		case provider.RoleToolResult:
			msgs = append(msgs, wireMessage{Role: "tool", Content: m.Text, ToolCallID: m.ToolCallID})
		default:
			msgs = append(msgs, wireMessage{Role: "user", Content: m.Text})
		}
	}
	body["model"] = req.Model
	body["messages"] = msgs
	body["stream"] = true
	body["stream_options"] = map[string]any{"include_usage": true}
	if req.MaxOut > 0 {
		body["max_tokens"] = req.MaxOut
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Schema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name": t.Name, "description": t.Description, "parameters": schema,
				},
			})
		}
		body["tools"] = tools
	}
	return body
}

// ---- response ----

type chunk struct {
	Error   json.RawMessage `json:"error"`
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

type pendingCall struct {
	id, name string
	args     strings.Builder
}

func (p *Provider) parse(ctx context.Context, req provider.Request, r io.Reader, yield func(provider.Part, error) bool) {
	calls := map[int]*pendingCall{}
	var (
		reason       string
		haveReason   bool
		sawToolCalls bool
		in, out      int
		done         bool
	)
	flushCalls := func() bool {
		idx := make([]int, 0, len(calls))
		for i := range calls {
			idx = append(idx, i)
		}
		sort.Ints(idx)
		for _, i := range idx {
			c := calls[i]
			id := c.id
			if id == "" {
				id = "call_" + strconv.Itoa(i)
			}
			args := c.args.String()
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			sawToolCalls = true
			if !yield(provider.ToolCall{ID: id, Name: c.name, Arguments: []byte(args)}, nil) {
				return false
			}
		}
		calls = map[int]*pendingCall{}
		return true
	}

	br := bufio.NewReaderSize(r, 64<<10)
	for !done {
		line, err := br.ReadString('\n')
		if err != nil && line == "" {
			if ctx.Err() != nil {
				yield(nil, ctx.Err())
				return
			}
			if errors.Is(err, io.EOF) {
				break
			}
			yield(nil, p.fail(req, err))
			return
		}
		line = strings.TrimRight(line, "\r\n")
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue // comments, event names, blank separators
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			done = true
			break
		}
		if data == "" {
			continue
		}
		var ch chunk
		if json.Unmarshal([]byte(data), &ch) != nil {
			continue // ignore malformed keep-alives
		}
		if len(ch.Error) > 0 && string(ch.Error) != "null" {
			yield(nil, streamError(p.cfg.ID, req.Model, ch.Error))
			return
		}
		for _, c := range ch.Choices {
			d := c.Delta
			rs := d.ReasoningContent
			if rs == "" {
				rs = d.Reasoning
			}
			if rs != "" && !yield(provider.ReasoningDelta{Text: rs}, nil) {
				return
			}
			if d.Content != "" && !yield(provider.TextDelta{Text: d.Content}, nil) {
				return
			}
			for _, tc := range d.ToolCalls {
				pc := calls[tc.Index]
				if pc == nil {
					pc = &pendingCall{}
					calls[tc.Index] = pc
				}
				if tc.ID != "" {
					pc.id = tc.ID
				}
				if tc.Function.Name != "" {
					pc.name = tc.Function.Name
				}
				pc.args.WriteString(tc.Function.Arguments)
			}
			if c.FinishReason != nil && *c.FinishReason != "" {
				reason, haveReason = *c.FinishReason, true
				if !flushCalls() {
					return
				}
			}
		}
		if ch.Usage != nil {
			in, out = ch.Usage.PromptTokens, ch.Usage.CompletionTokens
			if !yield(provider.Usage{InputTokens: in, OutputTokens: out}, nil) {
				return
			}
		}
	}
	if !haveReason {
		if ctx.Err() != nil {
			yield(nil, ctx.Err())
			return
		}
		yield(nil, provider.Dropped(p.cfg.ID, req.Model))
		return
	}
	yield(provider.Finish{Reason: mapReason(reason, sawToolCalls), InputTokens: in, OutputTokens: out}, nil)
}

func mapReason(r string, sawToolCalls bool) provider.FinishReason {
	switch r {
	case "tool_calls", "function_call":
		return provider.FinishToolCalls
	case "length":
		return provider.FinishLength
	case "content_filter", "error":
		return provider.FinishError
	}
	if sawToolCalls {
		return provider.FinishToolCalls
	}
	return provider.FinishStop
}

// streamError turns an error object received inside the stream into a typed error.
func streamError(providerID, model string, raw json.RawMessage) error {
	var obj struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
		Type    string `json:"type"`
	}
	msg := string(raw)
	status := 0
	if json.Unmarshal(raw, &obj) == nil {
		if obj.Message != "" {
			msg = obj.Message
		}
		switch c := obj.Code.(type) {
		case float64:
			status = int(c)
		case string:
			status, _ = strconv.Atoi(c)
		}
	}
	if status >= 400 {
		return provider.FromStatus(providerID, model, status, msg)
	}
	return provider.NewError(providerID, model, 0, provider.KindServer, msg)
}
