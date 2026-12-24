// Package openaicompat streams chat completions over SSE from any server that
// speaks the OpenAI-compatible wire format. The bellu and openrouter
// providers are presets of this adapter.
package openaicompat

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
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

// ID is the provider id of the generic adapter.
const ID = "openai-compatible"

// Config configures one adapter instance.
type Config struct {
	ID      string // provider id; defaults to ID
	BaseURL string // for example https://host/v1; "/chat/completions" is appended
	// BaseURLFunc, when set and non-empty, overrides BaseURL on every request.
	BaseURLFunc func() string
	APIKey      func() string // optional; called per request; empty means no Authorization header
	// KeyHeader names the header that carries the key as is (for example
	// "api-key"). Empty sends it as "Authorization: Bearer <key>".
	KeyHeader   string
	RequireKey  bool              // NeedsCredentials result
	Headers     map[string]string // extra request headers
	Options     map[string]any    // extra top-level body fields (for example reasoning_effort)
	IdleTimeout time.Duration     // 0 uses provider.DefaultStreamIdleTimeout
	Client      *http.Client      // optional; defaults to a client without an overall timeout
	// CacheKey sends the plan's key as prompt_cache_key.
	CacheKey bool
	// Gateway marks the server as a router to many upstreams: cache marks
	// are sent only for the models whose upstream needs them (see
	// provider.CachePlan.GatewayMarks).
	Gateway bool
	// Compat carries the catalog compatibility hints of the model. The
	// adapter acts on them in a later task; the zero value keeps today's
	// behavior.
	Compat Compat
	// Mistral selects the Mistral chat dialect. Zero keeps today's behavior.
	Mistral bool
}

// Compat carries the catalog compatibility hints of a model.
type Compat struct {
	ReasoningField string // interleaved field to echo back
	MaxTokensField string // "max_tokens" | "max_completion_tokens"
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

// baseURL returns the live BaseURLFunc value when non-empty, else BaseURL.
func (p *Provider) baseURL() string {
	if p.cfg.BaseURLFunc != nil {
		if u := strings.TrimSpace(p.cfg.BaseURLFunc()); u != "" {
			return u
		}
	}
	return p.cfg.BaseURL
}
func (p *Provider) ID() string             { return p.cfg.ID }
func (p *Provider) NeedsCredentials() bool { return p.cfg.RequireKey }

// Endpoint returns the chat completions URL.
func (p *Provider) Endpoint() string {
	return strings.TrimRight(p.baseURL(), "/") + "/chat/completions"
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
	b, sent := p.requestBody(req)
	if sent {
		yield = markReasoningSent(yield)
	}
	body, err := json.Marshal(b)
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
			if p.cfg.KeyHeader != "" {
				hr.Header.Set(p.cfg.KeyHeader, key)
			} else {
				hr.Header.Set("Authorization", "Bearer "+key)
			}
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
		yield(nil, provider.FromBody(p.cfg.ID, req.Model, resp.StatusCode, errorMessage(raw), string(raw)).WithRetryAfter(resp.Header, time.Now()))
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
	// Extra holds additional top-level fields (reasoning_content,
	// reasoning_details, ...). It never overrides a field above.
	Extra map[string]any `json:"-"`
}

// MarshalJSON writes the message; with an empty Extra the output is the
// plain struct encoding. Extra keys follow the struct fields in sorted order.
func (m wireMessage) MarshalJSON() ([]byte, error) {
	type plain wireMessage
	b, err := json.Marshal(plain(m))
	if err != nil || len(m.Extra) == 0 {
		return b, err
	}
	keys := make([]string, 0, len(m.Extra))
	for k := range m.Extra {
		switch k {
		case "role", "content", "tool_calls", "tool_call_id":
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b = b[:len(b)-1] // drop the closing brace
	for _, k := range keys {
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(m.Extra[k])
		if err != nil {
			return nil, err
		}
		b = append(b, ',')
		b = append(b, kb...)
		b = append(b, ':')
		b = append(b, vb...)
	}
	return append(b, '}'), nil
}

type wireToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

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

// requestBody builds the body and merges the reasoning options for
// req.Reasoning over cfg.Options and req.Options (Req 3.6, 3.10). It reports
// whether the merge wrote a key.
func (p *Provider) requestBody(req provider.Request) (map[string]any, bool) {
	body := p.buildBody(req)
	return body, variant.Merge(body, p.reasoningOpts(req))
}

// defaultPackage is the route package of a request built outside the agent
// loop: OpenRouter for the openrouter provider or host, else the generic
// chat-completions package.
func (p *Provider) defaultPackage() string {
	if p.cfg.ID == "openrouter" || strings.Contains(p.baseURL(), "openrouter.ai") {
		return variant.PkgOpenRouter
	}
	return variant.PkgOpenAICompatible
}

// reasoningOpts is the body fields of the variant selected for req.Reasoning,
// or nil when the effort selects none (Req 4.13, 4.14).
func (p *Provider) reasoningOpts(req provider.Request) map[string]any {
	if req.Info == nil && req.MaxOut == 0 {
		// Synthesized info needs an output limit for budget variants.
		req.MaxOut = defaultOutputLimit
	}
	v, ok := variant.Select(variant.InfoFor(req, p.defaultPackage()), req.Reasoning)
	if !ok {
		return nil
	}
	return variant.ChatWire(v)
}

// defaultOutputLimit bounds budget variants of a request without model info
// or max output; it is not sent as max_tokens.
const defaultOutputLimit = 32000

// maxTokensField is the body field that carries req.MaxOut (Req 4.15, 4.16).
func (p *Provider) maxTokensField(req provider.Request) string {
	if req.Info != nil && req.Info.MaxTokensField != "" {
		return req.Info.MaxTokensField
	}
	if p.cfg.Compat.MaxTokensField != "" {
		return p.cfg.Compat.MaxTokensField
	}
	return "max_tokens"
}

// buildBody builds the body without reasoning options.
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
	nsys := len(msgs)
	providerID := p.cfg.ID
	if req.Info != nil && req.Info.ProviderID != "" && p.cfg.ID == ID {
		providerID = req.Info.ProviderID
	}
	family := familyOf(providerID, req.Model, p.cfg.Mistral)
	var ids []string
	for _, m := range req.Messages {
		for _, tc := range m.ToolCalls {
			ids = append(ids, tc.ID)
		}
		if m.Role == provider.RoleToolResult {
			ids = append(ids, m.ToolCallID)
		}
	}
	norm := idNormalizer(family, ids)
	field := p.cfg.Compat.ReasoningField
	if req.Info != nil && req.Info.ReasoningField != "" {
		field = req.Info.ReasoningField
	}
	openrouter := p.cfg.ID == "openrouter" || p.defaultPackage() == variant.PkgOpenRouter ||
		(req.Info != nil && req.Info.Package == variant.PkgOpenRouter)
	// Tool images ride in one user message after the tool results
	// (openai-chat.ts flushAttachments).
	var pendingImages []map[string]any
	flushImages := func() {
		if len(pendingImages) > 0 {
			msgs = append(msgs, wireMessage{Role: "user", Content: pendingImages})
			pendingImages = nil
		}
	}
	for _, m := range req.Messages {
		if m.Role != provider.RoleToolResult {
			flushImages()
		}
		switch m.Role {
		case provider.RoleAssistant:
			wm := wireMessage{Role: "assistant", Extra: lowerReasoning(m.Blocks, field, openrouter, req.Reasoning)}
			if m.Text != "" || len(m.ToolCalls) == 0 {
				wm.Content = m.Text
			}
			for _, tc := range m.ToolCalls {
				w := wireToolCall{ID: norm(tc.ID), Type: "function"}
				w.Function.Name = tc.Name
				w.Function.Arguments = string(tc.Arguments)
				if w.Function.Arguments == "" {
					w.Function.Arguments = "{}"
				}
				wm.ToolCalls = append(wm.ToolCalls, w)
			}
			msgs = append(msgs, wm)
		case provider.RoleToolResult:
			msgs = append(msgs, wireMessage{Role: "tool", Content: m.Text, ToolCallID: norm(m.ToolCallID)})
			for _, im := range m.ToolImages {
				pendingImages = append(pendingImages, map[string]any{"type": "image_url", "image_url": map[string]any{
					"url": "data:" + im.MediaType + ";base64," + base64.StdEncoding.EncodeToString(im.Data)}})
			}
		default:
			if len(m.Images) == 0 {
				msgs = append(msgs, wireMessage{Role: "user", Content: m.Text})
				continue
			}
			parts := []map[string]any{{"type": "text", "text": m.Text}}
			for _, im := range m.Images {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{
					"url": "data:" + im.MediaType + ";base64," + base64.StdEncoding.EncodeToString(im.Data)}})
			}
			msgs = append(msgs, wireMessage{Role: "user", Content: parts})
		}
	}
	flushImages()
	if family == idFamilyMistral {
		msgs = append(msgs[:nsys], mistralRules(msgs[nsys:])...)
	}
	var marks provider.CacheMarks
	if p.cfg.Gateway {
		marks = req.Cache.GatewayMarks(req.Model, len(req.Tools), nsys, len(msgs)-nsys)
	}
	for _, i := range marks.System {
		markContent(&msgs[i], req.Cache)
	}
	for _, i := range marks.Messages {
		markContent(&msgs[nsys+i], req.Cache)
	}
	body["model"] = req.Model
	body["messages"] = msgs
	if key := req.Cache.CacheKey(); p.cfg.CacheKey && key != "" {
		body["prompt_cache_key"] = key
	}
	body["stream"] = true
	body["stream_options"] = map[string]any{"include_usage": true}
	if req.MaxOut > 0 {
		body[p.maxTokensField(req)] = req.MaxOut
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
		if marks.Tool {
			tools[len(tools)-1]["cache_control"] = cacheControl(req.Cache)
		}
		body["tools"] = tools
		if req.ToolChoice == provider.ToolChoiceNone {
			body["tool_choice"] = "none"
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

// markContent turns a text content into one text part that carries the
// cache mark. A message without text (an assistant message holding only
// tool calls) has nowhere to put the mark and stays as it is.
func markContent(m *wireMessage, c provider.CachePlan) {
	text, ok := m.Content.(string)
	if !ok || text == "" {
		return
	}
	m.Content = []map[string]any{{"type": "text", "text": text, "cache_control": cacheControl(c)}}
}

// textMarker is the ReasoningEnd signature of reasoning that streamed only as
// plain text. The agent stores and replays only signed reasoning parts, so
// the marker makes such text replayable; decodeDetails reads it as no details.
const textMarker = "openaicompat:text"

// ---- response ----

type chunk struct {
	Error   json.RawMessage `json:"error"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
			reasoningFields
			ToolCalls []struct {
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
	Usage *usageWire `json:"usage"`
}

// usageWire is the chat completions usage object. prompt_tokens is the total
// input. Servers name the cached part differently: prompt_tokens_details
// (OpenAI, OpenRouter), prompt_cache_hit_tokens (DeepSeek) or a top-level
// cached_tokens; cache writes come as prompt_tokens_details.cache_write_tokens
// or cache_creation_input_tokens.
type usageWire struct {
	PromptTokens       int  `json:"prompt_tokens"`
	CompletionTokens   int  `json:"completion_tokens"`
	CacheHitTokens     *int `json:"prompt_cache_hit_tokens"`
	CachedTokens       *int `json:"cached_tokens"`
	CacheCreatedTokens *int `json:"cache_creation_input_tokens"`
	Details            *struct {
		CachedTokens     *int `json:"cached_tokens"`
		CacheWriteTokens *int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails *struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func firstSet(vals ...*int) int {
	for _, v := range vals {
		if v != nil {
			return max(*v, 0)
		}
	}
	return 0
}

func (u *usageWire) part() provider.Usage {
	var read, write *int
	if d := u.Details; d != nil {
		read, write = d.CachedTokens, d.CacheWriteTokens
	}
	cr := firstSet(read, u.CacheHitTokens, u.CachedTokens)
	cw := firstSet(write, u.CacheCreatedTokens)
	// The cache counts are parts of the input; a server that reports more
	// keeps the input at least their sum.
	var rt *int
	if d := u.CompletionDetails; d != nil {
		rt = d.ReasoningTokens
	}
	return provider.Usage{InputTokens: max(u.PromptTokens, cr+cw), OutputTokens: u.CompletionTokens,
		CacheReadTokens: cr, CacheWriteTokens: cw, ReasoningTokens: min(firstSet(rt), max(u.CompletionTokens, 0))}
}

type pendingCall struct {
	id, name string
	args     strings.Builder
	started  bool // ToolInputStart was yielded
	sent     int  // bytes of args already yielded as ToolInputDelta
}

// streamInput yields ToolInputStart once the call has an id and a name, then
// every argument byte not yet sent as a ToolInputDelta.
func (pc *pendingCall) streamInput(yield func(provider.Part, error) bool) bool {
	if !pc.started {
		if pc.id == "" || pc.name == "" {
			return true
		}
		pc.started = true
		if !yield(provider.ToolInputStart{ID: pc.id, Name: pc.name}, nil) {
			return false
		}
	}
	if s := pc.args.String(); len(s) > pc.sent {
		d := s[pc.sent:]
		pc.sent = len(s)
		return yield(provider.ToolInputDelta{ID: pc.id, Text: d}, nil)
	}
	return true
}

func (p *Provider) parse(ctx context.Context, req provider.Request, r io.Reader, yield func(provider.Part, error) bool) {
	calls := map[int]*pendingCall{}
	var (
		reason       string
		haveReason   bool
		sawToolCalls bool
		use          provider.Usage
		done         bool
		// Open reasoning block: scalar text seen, details collected.
		rText   bool
		rScalar bool
		rOpen   bool
		details []detail
	)
	// endReasoning closes the open block with its signature: the encoded
	// details, or textMarker when only plain text streamed.
	endReasoning := func() bool {
		if !rOpen {
			return true
		}
		sig := encodeDetails(details)
		if sig == "" && rText {
			sig = textMarker
		}
		rText, rScalar, rOpen, details = false, false, false, nil
		return yield(provider.ReasoningEnd{Signature: sig}, nil)
	}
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
			_, rs := reasoningDelta(d.reasoningFields)
			if rs != "" {
				rScalar = true
			}
			if len(d.Details) > 0 {
				details = appendDetails(details, d.Details)
				rOpen = true
				if rs == "" {
					rs = detailText(d.Details, rScalar)
				}
			}
			if rs != "" {
				rText, rOpen = true, true
				if !yield(provider.ReasoningDelta{Text: rs}, nil) {
					return
				}
			}
			if d.Content != "" {
				if !endReasoning() || !yield(provider.TextDelta{Text: d.Content}, nil) {
					return
				}
			}
			for _, tc := range d.ToolCalls {
				if !endReasoning() {
					return
				}
				pc := calls[tc.Index]
				if pc == nil {
					pc = &pendingCall{}
					calls[tc.Index] = pc
				}
				if tc.ID != "" && !pc.started {
					pc.id = tc.ID
				}
				if tc.Function.Name != "" {
					pc.name = tc.Function.Name
				}
				pc.args.WriteString(tc.Function.Arguments)
				if !pc.streamInput(yield) {
					return
				}
			}
			if c.FinishReason != nil && *c.FinishReason != "" {
				reason, haveReason = *c.FinishReason, true
				if !flushCalls() {
					return
				}
			}
		}
		if ch.Usage != nil {
			use = ch.Usage.part()
			if !yield(use, nil) {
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
	if !endReasoning() {
		return
	}
	yield(provider.Finish{Reason: mapReason(reason, sawToolCalls), InputTokens: use.InputTokens, OutputTokens: use.OutputTokens,
		CacheReadTokens: use.CacheReadTokens, CacheWriteTokens: use.CacheWriteTokens, ReasoningTokens: use.ReasoningTokens}, nil)
}

func mapReason(r string, sawToolCalls bool) provider.FinishReason {
	switch r {
	case "tool_calls", "function_call":
		return provider.FinishToolCalls
	case "length":
		return provider.FinishLength
	case "content_filter", "error":
		return provider.FinishError
	case "stop", "end_turn", "eos", "stop_sequence":
		// Some servers say stop even when the reply carries calls.
		if sawToolCalls {
			return provider.FinishToolCalls
		}
		return provider.FinishStop
	}
	return provider.FinishUnknown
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
	if code, ok := obj.Code.(string); ok && code != "" && status == 0 {
		msg = code + ": " + msg // keeps codes such as context_length_exceeded visible
	}
	return provider.StreamError(providerID, model, 0, provider.KindServer, msg)
}
