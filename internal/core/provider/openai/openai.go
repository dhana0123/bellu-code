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
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

// ID is the provider id.
const ID = "openai"

// DefaultBaseURL is the OpenAI API root; "/responses" is appended.
const DefaultBaseURL = "https://api.openai.com/v1"

// Config configures one adapter instance.
type Config struct {
	ID      string // provider id; defaults to ID
	BaseURL string // defaults to DefaultBaseURL
	// BaseURLFunc, when set and non-empty, overrides BaseURL on every request
	// (providers.<id>.endpoint read from the live config).
	BaseURLFunc func() string
	APIKey      func() string // called per request; empty means no Authorization header
	// KeyHeader names the header that carries the key as is (for example
	// "api-key"). Empty sends it as "Authorization: Bearer <key>".
	KeyHeader string
	// Package is the route package used to pick reasoning variants when the
	// request has no model info; defaults to variant.PkgOpenAI.
	Package      string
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

// baseURL returns the live BaseURLFunc value when it is non-empty, else the
// configured base URL.
func (p *Provider) baseURL() string {
	if p.cfg.BaseURLFunc != nil {
		if u := strings.TrimSpace(p.cfg.BaseURLFunc()); u != "" {
			return u
		}
	}
	return p.cfg.BaseURL
}
func (p *Provider) pkg() string {
	if p.cfg.Package != "" {
		return p.cfg.Package
	}
	return variant.PkgOpenAI
}
func (p *Provider) ID() string             { return p.cfg.ID }
func (p *Provider) NeedsCredentials() bool { return true }

// Endpoint returns the Responses URL.
func (p *Provider) Endpoint() string {
	return strings.TrimRight(p.baseURL(), "/") + "/responses"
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
	b, sent := p.body(req)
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

// mergeInclude returns the union of two include lists without duplicates.
func mergeInclude(a, b any) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range []any{a, b} {
		switch s := l.(type) {
		case []string:
			for _, x := range s {
				if !seen[x] {
					seen[x] = true
					out = append(out, x)
				}
			}
		case []any:
			for _, e := range s {
				if x, ok := e.(string); ok && !seen[x] {
					seen[x] = true
					out = append(out, x)
				}
			}
		}
	}
	return out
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
	// The selected variant's effort and summary win over caller sub-keys;
	// include is the union with encrypted content listed once.
	sent := false
	topReq, markers := p.effortUpdates(req, body)
	if v, ok := variant.Select(variant.InfoFor(req, p.pkg()), topReq.Reasoning); ok {
		wire := variant.ResponsesWire(v)
		if r, ok := wire["reasoning"].(map[string]any); ok && len(r) > 0 {
			merged, _ := body["reasoning"].(map[string]any)
			if merged == nil {
				merged = map[string]any{}
			}
			for k, val := range r {
				merged[k] = val
			}
			body["reasoning"] = merged
			sent = true
		}
		delete(wire, "reasoning")
		if inc, ok := wire["include"]; ok {
			body["include"] = mergeInclude(body["include"], inc)
			delete(wire, "include")
		}
		if variant.Merge(body, wire) {
			sent = true
		}
	}

	markerBefore := map[int]provider.EffortMarker{}
	for _, mk := range markers {
		markerBefore[mk.Before] = mk
	}
	// Reasoning items replay unless the turn runs with reasoning off (the
	// Reasoning_Fallback or an explicit off).
	replay := req.Reasoning != provider.EffortOff && req.Reasoning != provider.EffortNoReasoning
	input := make([]map[string]any, 0, len(req.Messages)+len(markers))
	for mi, m := range req.Messages {
		switch m.Role {
		case provider.RoleAssistant:
			if replay {
				input = append(input, reasoningItems(m.Blocks)...)
			}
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
			var output any = m.Text
			if len(m.ToolImages) > 0 {
				parts := []map[string]any{{"type": "input_text", "text": m.Text}}
				for _, im := range m.ToolImages {
					parts = append(parts, map[string]any{"type": "input_image",
						"image_url": "data:" + im.MediaType + ";base64," + base64.StdEncoding.EncodeToString(im.Data)})
				}
				output = parts
			}
			input = append(input, map[string]any{
				"type": "function_call_output", "call_id": m.ToolCallID, "output": output,
			})
		default:
			content := []map[string]any{{"type": "input_text", "text": m.Text}}
			for _, im := range m.Images {
				content = append(content, map[string]any{"type": "input_image",
					"image_url": "data:" + im.MediaType + ";base64," + base64.StdEncoding.EncodeToString(im.Data)})
			}
			if mk, ok := markerBefore[mi]; ok {
				// Consecutive updates are rejected: a newer one replaces its predecessor.
				if n := len(input); n > 0 && input[n-1]["type"] == "configuration_update" {
					input = input[:n-1]
				}
				input = append(input, map[string]any{"type": "configuration_update",
					"reasoning": map[string]any{"effort": mk.Effort}})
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

// effortUpdates resolves the effort markers of req for a model that takes
// configuration updates (GPT-6+). It returns req with the top-level effort
// frozen at the first turn's value, and the markers. Other models, requests
// without a change, and requests with automatic context management or the
// pro reasoning mode return req and no markers. body holds the caller
// options already merged.
func (p *Provider) effortUpdates(req provider.Request, body map[string]any) (provider.Request, []provider.EffortMarker) {
	id := req.Model
	if req.Info != nil {
		id = req.Info.ID
	}
	if !variant.SupportsEffortUpdates(variant.ProtoOpenAIResponses, id) {
		return req, nil
	}
	if _, ok := body["context_management"]; ok {
		return req, nil
	}
	if r, ok := body["reasoning"].(map[string]any); ok && r["mode"] == "pro" {
		return req, nil
	}
	info := variant.InfoFor(req, p.pkg())
	markers, top := provider.ResolveEffortUpdates(req.Messages, req.Reasoning, func(e provider.Effort) (string, bool) {
		if e.Rank() <= 0 {
			return "", false
		}
		v, ok := variant.Select(info, e)
		if !ok {
			return "", false
		}
		r, _ := variant.ResponsesWire(v)["reasoning"].(map[string]any)
		s, _ := r["effort"].(string)
		return s, s != ""
	})
	if len(markers) == 0 {
		return req, nil
	}
	req.Reasoning = top
	return req, markers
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
	// reasoning items
	EncryptedContent string `json:"encrypted_content"`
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
			if ev.Item != nil && ev.Item.Type == "reasoning" {
				// The encrypted item is what a stateless (store:false) request
				// replays; it closes the reasoning part its summary streamed into.
				if sig := reasoningSignature(ev.Item); sig != "" && !yield(provider.ReasoningEnd{Signature: sig}, nil) {
					return
				}
			}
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
			yield(nil, streamError(p.cfg.ID, req.Model, 0, e.Code, e.Message, data))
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
			yield(nil, streamError(p.cfg.ID, req.Model, ev.Status, code, msg, data))
			return
		}
	}
	if ctx.Err() != nil {
		yield(nil, ctx.Err())
		return
	}
	yield(nil, provider.Dropped(p.cfg.ID, req.Model))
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
func streamError(id, model string, status int, code, msg, raw string) error {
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
		return provider.FromStatus(id, model, status, text)
	}
	return provider.StreamError(id, model, 0, provider.KindServer, text)
}

// reasoningPrefix marks a ReasoningEnd signature that holds a Responses
// reasoning item.
const reasoningPrefix = "oai-reasoning:"

type reasoningSig struct {
	ID               string `json:"id"`
	EncryptedContent string `json:"encrypted_content"`
}

// reasoningSignature is the stored form of a reasoning output item: its id
// and encrypted content. An item without encrypted content cannot be
// replayed statelessly and yields "".
func reasoningSignature(it *itemWire) string {
	if it.EncryptedContent == "" {
		return ""
	}
	b, err := json.Marshal(reasoningSig{ID: it.ID, EncryptedContent: it.EncryptedContent})
	if err != nil {
		return ""
	}
	return reasoningPrefix + string(b)
}

// reasoningItems are the reasoning input items of an assistant message, in
// stored order, as openai-responses.ts replays them: id, summary and
// encrypted content. Thinking blocks with another signature are skipped.
func reasoningItems(blocks []provider.Block) []map[string]any {
	var out []map[string]any
	for _, b := range blocks {
		if b.Kind != provider.BlockThinking {
			continue
		}
		raw, ok := strings.CutPrefix(b.Signature, reasoningPrefix)
		if !ok {
			continue
		}
		var sig reasoningSig
		if json.Unmarshal([]byte(raw), &sig) != nil || sig.EncryptedContent == "" {
			continue
		}
		summary := []map[string]any{}
		if b.Text != "" {
			summary = append(summary, map[string]any{"type": "summary_text", "text": b.Text})
		}
		item := map[string]any{"type": "reasoning", "summary": summary, "encrypted_content": sig.EncryptedContent}
		if sig.ID != "" {
			item["id"] = sig.ID
		}
		out = append(out, item)
	}
	return out
}
