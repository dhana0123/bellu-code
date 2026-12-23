// Package openai streams the OpenAI Responses API (POST /responses) over SSE
// and maps its events to provider parts.
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	reasoningpkg "github.com/dhana0123/bellu-code/internal/core/provider/reasoning"
)

// ID is the provider id.
const ID = "openai"

// DefaultBaseURL is the OpenAI API root; "/responses" is appended.
const DefaultBaseURL = "https://api.openai.com/v1"

// Config configures one adapter instance.
type Config struct {
	BaseURL      string            // defaults to DefaultBaseURL
	APIKey       func() string     // called per request; empty means no Authorization header
	Organization string            // sent as OpenAI-Organization when set
	Project      string            // sent as OpenAI-Project when set
	Headers      map[string]string // extra request headers
	Options      map[string]any    // extra top-level body fields, overridden by Request.Options
	IdleTimeout  time.Duration     // 0 uses provider.DefaultStreamIdleTimeout
	Client       *http.Client      // optional; defaults to a client without an overall timeout
}

// Provider is the OpenAI Responses provider.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New returns a provider for cfg.
func New(cfg Config) *Provider {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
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

func (p *Provider) ID() string             { return ID }
func (p *Provider) NeedsCredentials() bool { return true }

// Endpoint returns the Responses URL.
func (p *Provider) Endpoint() string {
	return strings.TrimRight(p.cfg.BaseURL, "/") + "/responses"
}

// Stream sends req and yields parts in arrival order, ending with one Finish.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) {
		p.stream(ctx, req, yield)
	}
}

func (p *Provider) fail(req provider.Request, err error) error {
	return provider.FromTransport(ID, req.Model, err)
}

func (p *Provider) stream(ctx context.Context, req provider.Request, yield func(provider.Part, error) bool) {
	b, sent := p.body(req)
	if sent {
		yield = markReasoningSent(yield)
	}
	body, err := json.Marshal(b)
	if err != nil {
		yield(nil, provider.NewError(ID, req.Model, 0, provider.KindInvalidRequest, err.Error()))
		return
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint(), bytes.NewReader(body))
	if err != nil {
		yield(nil, provider.NewError(ID, req.Model, 0, provider.KindInvalidRequest, err.Error()))
		return
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	if p.cfg.Organization != "" {
		hr.Header.Set("OpenAI-Organization", p.cfg.Organization)
	}
	if p.cfg.Project != "" {
		hr.Header.Set("OpenAI-Project", p.cfg.Project)
	}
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
		yield(nil, provider.FromStatus(ID, req.Model, resp.StatusCode, errorMessage(raw)).WithRetryAfter(resp.Header, time.Now()))
		return
	}
	rc := provider.NewIdleReader(resp.Body, p.cfg.IdleTimeout, ID, req.Model)
	defer rc.Close()
	p.parse(ctx, req, rc, yield)
}

func (p *Provider) transportErr(ctx context.Context, req provider.Request, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return provider.NewError(ID, req.Model, 0, provider.KindTimeout, err.Error())
	}
	return p.fail(req, err)
}

func errorMessage(raw []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return strings.TrimSpace(string(raw))
}

// ---- request ----

// markReasoningSent wraps yield so every *provider.Error it passes on has
// ReasoningSent set (Req 4.1).
func markReasoningSent(yield func(provider.Part, error) bool) func(provider.Part, error) bool {
	return func(part provider.Part, err error) bool {
		var pe *provider.Error
		if errors.As(err, &pe) {
			pe.ReasoningSent = true
		}
		return yield(part, err)
	}
}

func (p *Provider) buildBody(req provider.Request) map[string]any {
	body, _ := p.body(req)
	return body
}

// body builds the request body and reports whether reasoning options mapped
// from req.Reasoning were written into it.
func (p *Provider) body(req provider.Request) (map[string]any, bool) {
	body := map[string]any{
		// Stateless replay, as in the reference route defaults.
		"store":   false,
		"include": []string{"reasoning.encrypted_content"},
	}
	for k, v := range p.cfg.Options {
		body[k] = v
	}
	for k, v := range req.Options {
		body[k] = v
	}
	// reasoning_effort / reasoning_summary fold into the reasoning object.
	reasoning := map[string]any{}
	if m, ok := body["reasoning"].(map[string]any); ok {
		for k, v := range m {
			reasoning[k] = v
		}
	}
	if v, ok := body["reasoning_effort"]; ok {
		delete(body, "reasoning_effort")
		reasoning["effort"] = v
	}
	if v, ok := body["reasoning_summary"]; ok {
		delete(body, "reasoning_summary")
		reasoning["summary"] = v
	}
	if len(reasoning) > 0 {
		body["reasoning"] = reasoning
	}
	// The selected effort replaces the reasoning object (Req 3.5).
	sent := reasoningpkg.Merge(body, reasoningpkg.OpenAIResponses(req.Reasoning))

	input := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		switch m.Role {
		case provider.RoleAssistant:
			if m.Text != "" {
				input = append(input, map[string]any{
					"type": "message", "role": "assistant", "status": "completed",
					"content": []map[string]any{{"type": "output_text", "text": m.Text}},
				})
			}
			for _, tc := range m.ToolCalls {
				args := string(tc.Arguments)
				if args == "" {
					args = "{}"
				}
				input = append(input, map[string]any{
					"type": "function_call", "call_id": tc.ID, "name": tc.Name, "arguments": args,
				})
			}
		case provider.RoleToolResult:
			input = append(input, map[string]any{
				"type": "function_call_output", "call_id": m.ToolCallID, "output": m.Text,
			})
		default:
			content := []map[string]any{{"type": "input_text", "text": m.Text}}
			for _, im := range m.Images {
				content = append(content, map[string]any{"type": "input_image",
					"image_url": "data:" + im.MediaType + ";base64," + base64.StdEncoding.EncodeToString(im.Data)})
			}
			input = append(input, map[string]any{"type": "message", "role": "user", "content": content})
		}
	}
	body["model"] = req.Model
	body["input"] = input
	body["stream"] = true
	var sys []string
	for _, s := range req.System {
		if s != "" {
			sys = append(sys, s)
		}
	}
	if len(sys) > 0 {
		body["instructions"] = strings.Join(sys, "\n")
	}
	if req.MaxOut > 0 {
		body["max_output_tokens"] = req.MaxOut
	}
	// The Responses API caches prefixes on its own; the key routes the
	// requests of one session to the same cache.
	if key := req.Cache.CacheKey(); key != "" {
		body["prompt_cache_key"] = key
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Schema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"type": "function", "name": t.Name, "description": t.Description,
				"parameters": schema, "strict": false,
			})
		}
		body["tools"] = tools
		if req.ToolChoice == provider.ToolChoiceNone {
			body["tool_choice"] = "none"
		}
	}
	return body, sent
}

// ---- response ----

// usageWire is the Responses usage object. input_tokens is the total input;
// the cached part is reported in input_tokens_details. The API reports no
// cache writes.
type usageWire struct {
	InputTokens        int `json:"input_tokens"`
	OutputTokens       int `json:"output_tokens"`
	InputTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

func (u *usageWire) part() provider.Usage {
	out := provider.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens}
	if d := u.InputTokensDetails; d != nil {
		out.CacheReadTokens = min(max(d.CachedTokens, 0), max(u.InputTokens, 0))
	}
	if d := u.OutputTokensDetails; d != nil {
		out.ReasoningTokens = min(max(d.ReasoningTokens, 0), max(u.OutputTokens, 0))
	}
	return out
}

type itemWire struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type errWire struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type event struct {
	Type        string    `json:"type"`
	Delta       string    `json:"delta"`
	ItemID      string    `json:"item_id"`
	OutputIndex int       `json:"output_index"`
	Arguments   *string   `json:"arguments"`
	Item        *itemWire `json:"item"`
	// error event
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Status  int      `json:"status"`
	Error   *errWire `json:"error"`
	// response.* events
	Response *struct {
		Output            []itemWire `json:"output"`
		Usage             *usageWire `json:"usage"`
		Error             *errWire   `json:"error"`
		IncompleteDetails *struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
	} `json:"response"`
}

type pendingCall struct {
	order   int
	callID  string
	name    string
	args    strings.Builder
	started bool // ToolInputStart was yielded
	emitted bool
}

func (p *Provider) parse(ctx context.Context, req provider.Request, r io.Reader, yield func(provider.Part, error) bool) {
	calls := map[string]*pendingCall{} // keyed by item id
	sawCall := false
	order := 0

	emit := func(c *pendingCall, args string) bool {
		if c.emitted {
			return true
		}
		c.emitted = true
		sawCall = true
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		return yield(provider.ToolCall{ID: c.callID, Name: c.name, Arguments: []byte(args)}, nil)
	}
	// start registers a function_call item and returns its pending entry.
	start := func(it *itemWire) *pendingCall {
		c := calls[it.ID]
		if c == nil {
			c = &pendingCall{order: order}
			order++
			calls[it.ID] = c
		}
		if it.CallID != "" {
			c.callID = it.CallID
		}
		if it.Name != "" {
			c.name = it.Name
		}
		return c
	}

	br := bufio.NewReaderSize(r, 64<<10)
	for {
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
		data, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev event
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "response.output_text.delta", "response.refusal.delta":
			if ev.Delta != "" && !yield(provider.TextDelta{Text: ev.Delta}, nil) {
				return
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta", "response.reasoning.delta":
			if ev.Delta != "" && !yield(provider.ReasoningDelta{Text: ev.Delta}, nil) {
				return
			}
		case "response.output_item.added":
			if ev.Item != nil && ev.Item.Type == "function_call" {
				c := start(ev.Item)
				c.args.WriteString(ev.Item.Arguments)
				if c.callID != "" && !c.started && !c.emitted {
					c.started = true
					if !yield(provider.ToolInputStart{ID: c.callID, Name: c.name}, nil) {
						return
					}
					if ev.Item.Arguments != "" && !yield(provider.ToolInputDelta{ID: c.callID, Text: ev.Item.Arguments}, nil) {
						return
					}
				}
			}
		case "response.function_call_arguments.delta":
			if c := calls[ev.ItemID]; c != nil {
				c.args.WriteString(ev.Delta)
				if c.started && !c.emitted && ev.Delta != "" && !yield(provider.ToolInputDelta{ID: c.callID, Text: ev.Delta}, nil) {
					return
				}
			}
		case "response.function_call_arguments.done":
			if c := calls[ev.ItemID]; c != nil && ev.Arguments != nil {
				c.args.Reset()
				c.args.WriteString(*ev.Arguments)
			}
		case "response.output_item.done":
			if ev.Item != nil && ev.Item.Type == "function_call" {
				c := start(ev.Item)
				args := ev.Item.Arguments
				if args == "" {
					args = c.args.String()
				}
				if !emit(c, args) {
					return
				}
			}
		case "response.completed", "response.incomplete":
			if ev.Response != nil {
				// Some compatible servers skip output_item.done; recover from the final output.
				for i := range ev.Response.Output {
					it := &ev.Response.Output[i]
					if it.Type != "function_call" {
						continue
					}
					c := start(it)
					args := it.Arguments
					if args == "" {
						args = c.args.String()
					}
					if !emit(c, args) {
						return
					}
				}
			}
			// Flush calls that never got an item.done and never appeared in the output.
			pend := make([]*pendingCall, 0, len(calls))
			for _, c := range calls {
				if !c.emitted {
					pend = append(pend, c)
				}
			}
			sort.Slice(pend, func(i, j int) bool { return pend[i].order < pend[j].order })
			for _, c := range pend {
				if !emit(c, c.args.String()) {
					return
				}
			}
			var use provider.Usage
			reason := ""
			if ev.Response != nil {
				if u := ev.Response.Usage; u != nil {
					use = u.part()
					if !yield(use, nil) {
						return
					}
				}
				if d := ev.Response.IncompleteDetails; d != nil {
					reason = d.Reason
				}
			}
			yield(provider.Finish{Reason: mapReason(reason, sawCall), InputTokens: use.InputTokens, OutputTokens: use.OutputTokens,
				CacheReadTokens: use.CacheReadTokens, ReasoningTokens: use.ReasoningTokens}, nil)
			return
		case "response.failed":
			var e errWire
			if ev.Response != nil && ev.Response.Error != nil {
				e = *ev.Response.Error
			}
			yield(nil, streamError(req.Model, 0, e.Code, e.Message, data))
			return
		case "error":
			code, msg := ev.Code, ev.Message
			if ev.Error != nil {
				if code == "" {
					code = ev.Error.Code
				}
				if msg == "" {
					msg = ev.Error.Message
				}
			}
			yield(nil, streamError(req.Model, ev.Status, code, msg, data))
			return
		}
	}
	if ctx.Err() != nil {
		yield(nil, ctx.Err())
		return
	}
	yield(nil, provider.Dropped(ID, req.Model))
}

func mapReason(incomplete string, sawCall bool) provider.FinishReason {
	switch incomplete {
	case "max_output_tokens":
		return provider.FinishLength
	case "content_filter":
		return provider.FinishError
	case "":
		// A completed response has no incomplete reason.
		if sawCall {
			return provider.FinishToolCalls
		}
		return provider.FinishStop
	}
	return provider.FinishUnknown
}

// streamError turns a response.failed or error frame into a typed error.
func streamError(model string, status int, code, msg, raw string) error {
	if status == 0 {
		switch code {
		case "rate_limit_exceeded", "insufficient_quota":
			status = 429
		case "invalid_api_key", "invalid_authentication":
			status = 401
		case "model_not_found":
			status = 404
		case "context_length_exceeded", "invalid_prompt", "invalid_request_error":
			status = 400
		}
	}
	text := msg
	switch {
	case msg != "" && code != "":
		text = code + ": " + msg
	case msg == "" && code != "":
		text = code
	case msg == "":
		text = raw
	}
	if status >= 400 {
		return provider.FromStatus(ID, model, status, text)
	}
	return provider.StreamError(ID, model, 0, provider.KindServer, text)
}
