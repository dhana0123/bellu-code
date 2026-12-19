// Package anthropic streams the Anthropic Messages API over SSE.
package anthropic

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
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
)

const (
	// ID is the provider id.
	ID = "anthropic"
	// DefaultBaseURL is the public API root; "/messages?beta=true" is appended.
	DefaultBaseURL = "https://api.anthropic.com/v1"
	// APIVersion is sent as the anthropic-version header.
	APIVersion = "2023-06-01"
	// DefaultMaxTokens is used when Request.MaxOut is unset.
	DefaultMaxTokens = 32000
	// InterleavedThinkingBeta is always requested; the API ignores it where unsupported.
	InterleavedThinkingBeta = "interleaved-thinking-2025-05-14"

	minThinkingBudget = 1024
)

// Config configures one adapter instance.
type Config struct {
	ID          string            // defaults to ID
	BaseURL     string            // defaults to DefaultBaseURL
	APIKey      func() string     // sent as x-api-key
	AuthToken   func() string     // sent as Authorization: Bearer; used when APIKey is nil or empty
	Headers     map[string]string // extra request headers
	Options     map[string]any    // extra top-level body fields (for example thinking)
	IdleTimeout time.Duration     // 0 uses provider.DefaultStreamIdleTimeout
	Client      *http.Client
}

// Provider is the Anthropic Messages provider.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New returns a provider for cfg.
func New(cfg Config) *Provider {
	if cfg.ID == "" {
		cfg.ID = ID
	}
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

func (p *Provider) ID() string             { return p.cfg.ID }
func (p *Provider) NeedsCredentials() bool { return true }

// Endpoint returns the messages URL. The public API gets ?beta=true, as in the
// reference adapter; other hosts get the plain path.
func (p *Provider) Endpoint() string {
	u := strings.TrimRight(p.cfg.BaseURL, "/") + "/messages"
	if p.cfg.ID == ID {
		u += "?beta=true"
	}
	return u
}

// Stream sends req and yields parts in arrival order, ending with one Finish.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) { p.stream(ctx, req, yield) }
}

func (p *Provider) invalid(req provider.Request, msg string) error {
	return provider.NewError(p.cfg.ID, req.Model, 0, provider.KindInvalidRequest, msg)
}

func (p *Provider) stream(ctx context.Context, req provider.Request, yield func(provider.Part, error) bool) {
	body, err := json.Marshal(p.buildBody(req))
	if err != nil {
		yield(nil, p.invalid(req, err.Error()))
		return
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint(), bytes.NewReader(body))
	if err != nil {
		yield(nil, p.invalid(req, err.Error()))
		return
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	hr.Header.Set("anthropic-version", APIVersion)
	hr.Header.Set("anthropic-beta", InterleavedThinkingBeta)
	for k, v := range p.cfg.Headers {
		hr.Header.Set(k, v)
	}
	switch {
	case p.cfg.APIKey != nil && p.cfg.APIKey() != "":
		hr.Header.Set("x-api-key", p.cfg.APIKey())
	case p.cfg.AuthToken != nil && p.cfg.AuthToken() != "":
		hr.Header.Set("Authorization", "Bearer "+p.cfg.AuthToken())
	}
	resp, err := p.client.Do(hr)
	if err != nil {
		yield(nil, p.transportErr(ctx, req, err))
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		yield(nil, provider.FromStatus(p.cfg.ID, req.Model, resp.StatusCode, errorMessage(raw)).WithRetryAfter(resp.Header, time.Now()))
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
	return provider.FromTransport(p.cfg.ID, req.Model, err)
}

// errorMessage reads {"type":"error","error":{"type":..., "message":...}}.
// The type is kept in the text so request_too_large still reads as an
// overflow.
func errorMessage(raw []byte) string {
	var e struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && (e.Error.Message != "" || e.Error.Type != "") {
		return joinTypeMessage(e.Error.Type, e.Error.Message)
	}
	return strings.TrimSpace(string(raw))
}

func joinTypeMessage(typ, msg string) string {
	switch {
	case typ != "" && msg != "":
		return typ + ": " + msg
	case msg != "":
		return msg
	case typ != "":
		return typ
	}
	return "Anthropic Messages stream error"
}

// ---- request ----

var badIDChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func scrubID(id string) string { return badIDChars.ReplaceAllString(id, "_") }

type block map[string]any

type wireMessage struct {
	Role    string  `json:"role"`
	Content []block `json:"content"`
}

func (p *Provider) buildBody(req provider.Request) map[string]any {
	body := map[string]any{}
	for k, v := range p.cfg.Options {
		body[k] = v
	}
	for k, v := range req.Options {
		body[k] = v
	}
	maxTokens := req.MaxOut
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	body["model"] = req.Model
	body["stream"] = true
	body["max_tokens"] = maxTokens
	if t, ok := body["thinking"]; ok {
		body["thinking"] = fitThinking(t, maxTokens)
	}

	var system []block
	for _, s := range req.System {
		if s != "" {
			system = append(system, block{"type": "text", "text": s})
		}
	}
	if len(system) > 0 {
		body["system"] = system
	}

	var msgs []wireMessage
	for _, m := range req.Messages {
		switch m.Role {
		case provider.RoleAssistant:
			var content []block
			if strings.TrimSpace(m.Text) != "" {
				content = append(content, block{"type": "text", "text": m.Text})
			}
			for _, tc := range m.ToolCalls {
				var input any = map[string]any{}
				if len(bytes.TrimSpace(tc.Arguments)) > 0 {
					var v any
					if json.Unmarshal(tc.Arguments, &v) == nil && v != nil {
						input = v
					}
				}
				content = append(content, block{"type": "tool_use", "id": scrubID(tc.ID), "name": tc.Name, "input": input})
			}
			if len(content) > 0 {
				msgs = append(msgs, wireMessage{Role: "assistant", Content: content})
			}
		case provider.RoleToolResult:
			b := block{"type": "tool_result", "tool_use_id": scrubID(m.ToolCallID), "content": m.Text}
			if m.IsError {
				b["is_error"] = true
			}
			// Results answering one assistant turn share a single user message.
			if n := len(msgs); n > 0 && msgs[n-1].Role == "user" && allToolResults(msgs[n-1].Content) {
				msgs[n-1].Content = append(msgs[n-1].Content, b)
			} else {
				msgs = append(msgs, wireMessage{Role: "user", Content: []block{b}})
			}
		default:
			var content []block
			for _, im := range m.Images {
				content = append(content, block{"type": "image", "source": map[string]any{
					"type": "base64", "media_type": im.MediaType, "data": base64.StdEncoding.EncodeToString(im.Data)}})
			}
			if strings.TrimSpace(m.Text) != "" {
				content = append(content, block{"type": "text", "text": m.Text})
			}
			if len(content) == 0 {
				continue
			}
			msgs = append(msgs, wireMessage{Role: "user", Content: content})
		}
	}
	body["messages"] = msgs

	marks := req.Cache.Marks(len(req.Tools), len(system), len(msgs))
	for _, i := range marks.System {
		system[i]["cache_control"] = cacheControl(req.Cache)
	}
	for _, i := range marks.Messages {
		c := msgs[i].Content
		c[len(c)-1]["cache_control"] = cacheControl(req.Cache)
	}

	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Schema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "input_schema": schema})
		}
		if marks.Tool {
			tools[len(tools)-1]["cache_control"] = cacheControl(req.Cache)
		}
		body["tools"] = tools
		if req.ToolChoice == provider.ToolChoiceNone {
			body["tool_choice"] = map[string]any{"type": "none"}
		}
	}
	return body
}

// cacheControl is the ephemeral cache mark, with the plan's lifetime when set.
func cacheControl(c provider.CachePlan) map[string]any {
	m := map[string]any{"type": "ephemeral"}
	if c.TTL != "" {
		m["ttl"] = c.TTL
	}
	return m
}

func allToolResults(bs []block) bool {
	for _, b := range bs {
		if b["type"] != "tool_result" {
			return false
		}
	}
	return len(bs) > 0
}

// fitThinking accepts budgetTokens or budget_tokens, writes the wire name, and
// keeps the budget at least 1024 and below max_tokens.
func fitThinking(t any, maxTokens int) any {
	m, ok := t.(map[string]any)
	if !ok || m["type"] != "enabled" {
		return t
	}
	out := map[string]any{}
	for k, v := range m {
		if k != "budgetTokens" {
			out[k] = v
		}
	}
	raw, has := m["budget_tokens"]
	if !has {
		raw = m["budgetTokens"]
	}
	budget := minThinkingBudget
	switch n := raw.(type) {
	case int:
		budget = n
	case int64:
		budget = int(n)
	case float64:
		budget = int(n)
	}
	if budget >= maxTokens {
		budget = maxTokens - 1
	}
	if budget < minThinkingBudget {
		budget = minThinkingBudget
	}
	out["budget_tokens"] = budget
	return out
}

// ---- response ----

type event struct {
	Type    string `json:"type"`
	Index   *int   `json:"index"`
	Message *struct {
		Usage *usage `json:"usage"`
	} `json:"message"`
	ContentBlock *struct {
		Type     string          `json:"type"`
		ID       string          `json:"id"`
		Name     string          `json:"name"`
		Text     string          `json:"text"`
		Thinking string          `json:"thinking"`
		Input    json.RawMessage `json:"input"`
	} `json:"content_block"`
	Delta *struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage *usage `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type usage struct {
	InputTokens         *int `json:"input_tokens"`
	OutputTokens        *int `json:"output_tokens"`
	CacheCreationTokens *int `json:"cache_creation_input_tokens"`
	CacheReadTokens     *int `json:"cache_read_input_tokens"`
}

type usageState struct {
	nonCached, cacheRead, cacheWrite, out int
}

// merge applies right-biased field updates: message_delta repeats the totals.
func (s *usageState) merge(u *usage) {
	if u == nil {
		return
	}
	if u.InputTokens != nil {
		s.nonCached = *u.InputTokens
	}
	if u.CacheReadTokens != nil {
		s.cacheRead = *u.CacheReadTokens
	}
	if u.CacheCreationTokens != nil {
		s.cacheWrite = *u.CacheCreationTokens
	}
	if u.OutputTokens != nil {
		s.out = *u.OutputTokens
	}
}

func (s *usageState) in() int { return s.nonCached + s.cacheRead + s.cacheWrite }

func (s *usageState) part() provider.Usage {
	return provider.Usage{InputTokens: s.in(), OutputTokens: s.out, CacheReadTokens: s.cacheRead, CacheWriteTokens: s.cacheWrite}
}

type pendingTool struct {
	id, name string
	args     strings.Builder
}

func (p *Provider) parse(ctx context.Context, req provider.Request, r io.Reader, yield func(provider.Part, error) bool) {
	var (
		tools        = map[int]*pendingTool{}
		skip         = map[int]bool{} // server_tool_use and other provider-run blocks
		us           usageState
		stopReason   string
		sawToolCalls bool
		stopped      bool
	)
	br := bufio.NewReaderSize(r, 64<<10)
	for !stopped {
		line, err := br.ReadString('\n')
		if err != nil && line == "" {
			if ctx.Err() != nil {
				yield(nil, ctx.Err())
				return
			}
			if errors.Is(err, io.EOF) {
				break
			}
			yield(nil, provider.FromTransport(p.cfg.ID, req.Model, err))
			return
		}
		data, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data:")
		if !ok {
			continue // event names, comments, separators
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		var ev event
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "message_start":
			if ev.Message != nil {
				us.merge(ev.Message.Usage)
				if !yield(us.part(), nil) {
					return
				}
			}
		case "content_block_start":
			if ev.ContentBlock == nil || ev.Index == nil {
				continue
			}
			cb := ev.ContentBlock
			switch cb.Type {
			case "tool_use":
				pt := &pendingTool{id: cb.ID, name: cb.Name}
				tools[*ev.Index] = pt
				if !yield(provider.ToolInputStart{ID: cb.ID, Name: cb.Name}, nil) {
					return
				}
				if s := strings.TrimSpace(string(cb.Input)); s != "" && s != "null" && s != "{}" {
					pt.args.WriteString(s)
					if !yield(provider.ToolInputDelta{ID: cb.ID, Text: s}, nil) {
						return
					}
				}
			case "text":
				if cb.Text != "" && !yield(provider.TextDelta{Text: cb.Text}, nil) {
					return
				}
			case "thinking":
				if cb.Thinking != "" && !yield(provider.ReasoningDelta{Text: cb.Thinking}, nil) {
					return
				}
			default:
				skip[*ev.Index] = true
			}
		case "content_block_delta":
			if ev.Delta == nil || ev.Index == nil || skip[*ev.Index] {
				continue
			}
			d := ev.Delta
			switch d.Type {
			case "text_delta":
				if d.Text != "" && !yield(provider.TextDelta{Text: d.Text}, nil) {
					return
				}
			case "thinking_delta":
				if d.Thinking != "" && !yield(provider.ReasoningDelta{Text: d.Thinking}, nil) {
					return
				}
			case "input_json_delta":
				if pt := tools[*ev.Index]; pt != nil && d.PartialJSON != "" {
					pt.args.WriteString(d.PartialJSON)
					if !yield(provider.ToolInputDelta{ID: pt.id, Text: d.PartialJSON}, nil) {
						return
					}
				}
			}
		case "content_block_stop":
			if ev.Index == nil {
				continue
			}
			delete(skip, *ev.Index)
			if pt := tools[*ev.Index]; pt != nil {
				delete(tools, *ev.Index)
				sawToolCalls = true
				if !yield(finishTool(pt), nil) {
					return
				}
			}
		case "message_delta":
			us.merge(ev.Usage)
			if ev.Delta != nil && ev.Delta.StopReason != "" {
				stopReason = ev.Delta.StopReason
			}
			if ev.Usage != nil && !yield(us.part(), nil) {
				return
			}
		case "message_stop":
			stopped = true
		case "error":
			typ, msg := "", ""
			if ev.Error != nil {
				typ, msg = ev.Error.Type, ev.Error.Message
			}
			yield(nil, streamError(p.cfg.ID, req.Model, typ, msg))
			return
		}
	}
	if !stopped {
		if ctx.Err() != nil {
			yield(nil, ctx.Err())
			return
		}
		yield(nil, provider.Dropped(p.cfg.ID, req.Model))
		return
	}
	// Flush calls whose stop event never arrived, in index order.
	idx := make([]int, 0, len(tools))
	for i := range tools {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		sawToolCalls = true
		if !yield(finishTool(tools[i]), nil) {
			return
		}
	}
	yield(provider.Finish{Reason: mapReason(stopReason, sawToolCalls), InputTokens: us.in(), OutputTokens: us.out,
		CacheReadTokens: us.cacheRead, CacheWriteTokens: us.cacheWrite}, nil)
}

func finishTool(pt *pendingTool) provider.ToolCall {
	args := pt.args.String()
	if strings.TrimSpace(args) == "" {
		args = "{}"
	}
	return provider.ToolCall{ID: pt.id, Name: pt.name, Arguments: []byte(args)}
}

func mapReason(r string, sawToolCalls bool) provider.FinishReason {
	switch r {
	case "tool_use":
		return provider.FinishToolCalls
	case "max_tokens", "model_context_window_exceeded":
		return provider.FinishLength
	case "refusal":
		return provider.FinishError
	case "end_turn", "stop_sequence", "pause_turn":
		return provider.FinishStop
	case "":
		// Some proxies omit stop_reason; the calls seen decide.
		if sawToolCalls {
			return provider.FinishToolCalls
		}
		return provider.FinishStop
	}
	return provider.FinishUnknown
}

// streamError classifies an error event received inside an SSE stream.
func streamError(providerID, model, typ, msg string) error {
	m := joinTypeMessage(typ, msg)
	switch typ {
	case "rate_limit_error":
		return provider.NewError(providerID, model, 429, provider.KindRateLimit, m)
	case "overloaded_error", "api_error", "timeout_error":
		return provider.NewError(providerID, model, 0, provider.KindServer, m)
	case "authentication_error", "permission_error":
		return provider.NewError(providerID, model, 0, provider.KindAuth, m)
	case "not_found_error":
		return provider.NewError(providerID, model, 0, provider.KindUnknownModel, m)
	case "request_too_large":
		return provider.NewError(providerID, model, 0, provider.KindContextOverflow, m)
	case "invalid_request_error":
		return provider.StreamError(providerID, model, 0, provider.KindInvalidRequest, m)
	}
	return provider.StreamError(providerID, model, 0, provider.KindServer, m)
}
