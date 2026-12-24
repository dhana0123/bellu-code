// Package google streams the Gemini API (streamGenerateContent over SSE).
package google

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

const (
	// ID is the provider id.
	ID = "google"
	// DefaultBaseURL is the Generative Language API root.
	DefaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"
	// SkipThoughtSignature is Google's documented sentinel for replaying a
	// function call whose original thought signature was not kept.
	SkipThoughtSignature = "skip_thought_signature_validator"

	minThinkingBudget = 512
	// defaultOutputLimit sizes budget variants when neither the request nor the
	// catalog knows the model's output limit.
	defaultOutputLimit = 65536
)

// Config configures one adapter instance.
type Config struct {
	ID      string // defaults to ID
	BaseURL string // defaults to DefaultBaseURL
	// BaseURLFunc, when set and non-empty, overrides BaseURL on every request
	// (providers.<id>.endpoint read from the live config).
	BaseURLFunc func() string
	APIKey      func() string     // sent as x-goog-api-key
	Headers     map[string]string // extra request headers
	Options     map[string]any    // body-level options: cachedContent, safetySettings, serviceTier, thinkingConfig
	IdleTimeout time.Duration     // 0 uses provider.DefaultStreamIdleTimeout
	Client      *http.Client
}

// Provider is the Gemini provider.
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
func (p *Provider) ID() string             { return p.cfg.ID }
func (p *Provider) NeedsCredentials() bool { return true }

// Endpoint returns the streaming URL for model.
func (p *Provider) Endpoint(model string) string {
	return strings.TrimRight(p.baseURL(), "/") + "/models/" + url.PathEscape(model) + ":streamGenerateContent?alt=sse"
}

// Stream sends req and yields parts in arrival order, ending with one Finish.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) { p.stream(ctx, req, yield) }
}

func (p *Provider) invalid(req provider.Request, msg string) error {
	return provider.NewError(p.cfg.ID, req.Model, 0, provider.KindInvalidRequest, msg)
}

func (p *Provider) stream(ctx context.Context, req provider.Request, yield func(provider.Part, error) bool) {
	b, sent := p.buildBodyReasoning(req)
	if sent {
		yield = markReasoningSent(yield)
	}
	body, err := json.Marshal(b)
	if err != nil {
		yield(nil, p.invalid(req, err.Error()))
		return
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint(req.Model), bytes.NewReader(body))
	if err != nil {
		yield(nil, p.invalid(req, err.Error()))
		return
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	for k, v := range p.cfg.Headers {
		hr.Header.Set(k, v)
	}
	if p.cfg.APIKey != nil {
		if k := p.cfg.APIKey(); k != "" {
			hr.Header.Set("x-goog-api-key", k)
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
	return provider.FromTransport(p.cfg.ID, req.Model, err)
}

// errorMessage reads {"error":{"code":..,"message":..,"status":..}}.
func errorMessage(raw []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil {
		if e.Error.Message != "" {
			return e.Error.Message
		}
		if e.Error.Status != "" {
			return e.Error.Status
		}
	}
	return strings.TrimSpace(string(raw))
}

// ---- request ----

type part map[string]any

type content struct {
	Role  string `json:"role"`
	Parts []part `json:"parts"`
}

var legacyIDs = regexp.MustCompile(`(?i)^gemini(?:-live)?-(\d+)`)

// omitsCallIDs reports whether the model ignores or rejects function call ids
// (Gemini 1.x and 2.x). Every other model id gets them.
func omitsCallIDs(model string) bool {
	m := legacyIDs.FindStringSubmatch(model)
	if m == nil {
		return false
	}
	return m[1] == "1" || m[1] == "2"
}

// markReasoningSent sets ReasoningSent on every *provider.Error passed to
// yield (Req 4.1).
func markReasoningSent(yield func(provider.Part, error) bool) func(provider.Part, error) bool {
	return func(pt provider.Part, err error) bool {
		var pe *provider.Error
		if errors.As(err, &pe) {
			pe.ReasoningSent = true
		}
		return yield(pt, err)
	}
}

func (p *Provider) buildBody(req provider.Request) map[string]any {
	body, _ := p.buildBodyReasoning(req)
	return body
}

// buildBodyReasoning builds the request body and reports whether it carries
// reasoning options mapped from req.Reasoning (Req 3.7, 3.10).
func (p *Provider) buildBodyReasoning(req provider.Request) (map[string]any, bool) {
	body := map[string]any{}
	for _, opts := range []map[string]any{p.cfg.Options, req.Options} {
		for k, v := range opts {
			body[k] = v
		}
	}
	sent := false
	if req.Reasoning != "" {
		info := variant.InfoFor(req, variant.PkgGoogle)
		if info.OutputLimit <= 0 {
			info.OutputLimit = defaultOutputLimit
		}
		if v, ok := variant.Select(info, req.Reasoning); ok {
			sent = variant.Merge(body, variant.GoogleWire(v))
		}
	}

	gen := map[string]any{}
	if req.MaxOut > 0 {
		gen["maxOutputTokens"] = req.MaxOut
	}
	if tc, ok := body["thinkingConfig"]; ok {
		delete(body, "thinkingConfig")
		if f := fitThinking(tc, req.MaxOut); f != nil {
			gen["thinkingConfig"] = f
		}
	}
	if len(gen) > 0 {
		body["generationConfig"] = gen
	}

	var sys []part
	for _, s := range req.System {
		if s != "" {
			sys = append(sys, part{"text": s})
		}
	}
	if len(sys) > 0 {
		body["systemInstruction"] = map[string]any{"parts": sys}
	}

	omitIDs := omitsCallIDs(req.Model)
	names := map[string]string{} // tool call id -> name
	var contents []content
	// Gemini 2.5 ignores nested functionResponse parts; its tool images go in
	// a user turn after the results (gemini.ts routesLegacyToolMedia).
	legacyToolMedia := legacyToolMediaModel(req.Model)
	var pendingMedia []part
	flushMedia := func() {
		if len(pendingMedia) == 0 {
			return
		}
		contents = append(contents, content{Role: "user", Parts: append([]part{{"text": "Attached media from tool result:"}}, pendingMedia...)})
		pendingMedia = nil
	}
	for _, m := range req.Messages {
		if m.Role != provider.RoleToolResult {
			flushMedia()
		}
		switch m.Role {
		case provider.RoleAssistant:
			var parts []part
			if strings.TrimSpace(m.Text) != "" {
				parts = append(parts, part{"text": m.Text})
			}
			for i, tc := range m.ToolCalls {
				names[tc.ID] = tc.Name
				var args any = map[string]any{}
				if len(bytes.TrimSpace(tc.Arguments)) > 0 {
					var v any
					if json.Unmarshal(tc.Arguments, &v) == nil && v != nil {
						args = v
					}
				}
				fc := map[string]any{"name": tc.Name, "args": args}
				if !omitIDs {
					fc["id"] = tc.ID
				}
				pt := part{"functionCall": fc}
				// Parallel calls carry one signature, on the first call.
				if i == 0 {
					pt["thoughtSignature"] = SkipThoughtSignature
				}
				parts = append(parts, pt)
			}
			if len(parts) > 0 {
				contents = append(contents, content{Role: "model", Parts: parts})
			}
		case provider.RoleToolResult:
			fr := map[string]any{
				"name":     names[m.ToolCallID],
				"response": map[string]any{"name": names[m.ToolCallID], "content": m.Text},
			}
			if !omitIDs {
				fr["id"] = m.ToolCallID
			}
			for _, im := range m.ToolImages {
				ip := part{"inlineData": map[string]any{
					"mimeType": im.MediaType, "data": base64.StdEncoding.EncodeToString(im.Data)}}
				if legacyToolMedia {
					pendingMedia = append(pendingMedia, ip)
				} else {
					parts, _ := fr["parts"].([]part)
					fr["parts"] = append(parts, ip)
				}
			}
			pt := part{"functionResponse": fr}
			// Every response to a parallel call batch joins one user turn.
			if n := len(contents); n > 0 && contents[n-1].Role == "user" && hasFunctionResponse(contents[n-1].Parts) {
				contents[n-1].Parts = append(contents[n-1].Parts, pt)
			} else {
				contents = append(contents, content{Role: "user", Parts: []part{pt}})
			}
		default:
			var parts []part
			for _, im := range m.Images {
				parts = append(parts, part{"inlineData": map[string]any{
					"mimeType": im.MediaType, "data": base64.StdEncoding.EncodeToString(im.Data)}})
			}
			if strings.TrimSpace(m.Text) != "" {
				parts = append(parts, part{"text": m.Text})
			}
			if len(parts) == 0 {
				continue
			}
			contents = append(contents, content{Role: "user", Parts: parts})
		}
	}
	flushMedia()
	body["contents"] = contents

	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Schema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			decls = append(decls, map[string]any{"name": t.Name, "description": t.Description, "parametersJsonSchema": NormalizeSchema(schema)})
		}
		body["tools"] = []map[string]any{{"functionDeclarations": decls}}
		if req.ToolChoice == provider.ToolChoiceNone {
			body["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{"mode": "NONE"}}
		}
	}
	return body, sent
}

func hasFunctionResponse(ps []part) bool {
	for _, p := range ps {
		if _, ok := p["functionResponse"]; ok {
			return true
		}
	}
	return false
}

// fitThinking asks for thoughts unless includeThoughts is set, and fits a
// positive budget to at least 512 and below maxOut when maxOut is known.
// Budgets 0 (off) and -1 (dynamic) pass through unchanged.
func fitThinking(t any, maxOut int) map[string]any {
	m, ok := t.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	if _, has := out["includeThoughts"]; !has {
		out["includeThoughts"] = true
	}
	var budget int
	switch n := out["thinkingBudget"].(type) {
	case int:
		budget = n
	case int64:
		budget = int(n)
	case float64:
		budget = int(n)
	default:
		return out
	}
	if budget <= 0 {
		return out
	}
	if maxOut > 0 && budget >= maxOut {
		budget = maxOut - 1
	}
	if budget < minThinkingBudget {
		budget = minThinkingBudget
	}
	out["thinkingBudget"] = budget
	return out
}

// ---- response ----

type usageMetadata struct {
	PromptTokenCount        *int `json:"promptTokenCount"`
	ToolUsePromptTokenCount *int `json:"toolUsePromptTokenCount"`
	CandidatesTokenCount    *int `json:"candidatesTokenCount"`
	ThoughtsTokenCount      *int `json:"thoughtsTokenCount"`
	CachedContentTokenCount *int `json:"cachedContentTokenCount"`
}

func val(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

type chunk struct {
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
	Candidates []struct {
		Content *struct {
			Parts []struct {
				Text         string `json:"text"`
				Thought      bool   `json:"thought"`
				FunctionCall *struct {
					ID   string          `json:"id"`
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata *usageMetadata `json:"usageMetadata"`
}

func (p *Provider) parse(ctx context.Context, req provider.Request, r io.Reader, yield func(provider.Part, error) bool) {
	var (
		finishReason string
		blockReason  string
		sawToolCalls bool
		haveUsage    bool
		in, out      int
		reasoning    int
		cacheRead    int
		seenIDs      = map[string]bool{}
	)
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
			yield(nil, provider.FromTransport(p.cfg.ID, req.Model, err))
			return
		}
		data, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		var ev chunk
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		if ev.Error != nil {
			msg := ev.Error.Message
			if msg == "" {
				msg = ev.Error.Status
			}
			if msg == "" {
				msg = "Gemini provider error"
			}
			if ev.Error.Code > 0 {
				yield(nil, provider.FromStatus(p.cfg.ID, req.Model, ev.Error.Code, msg))
			} else {
				yield(nil, provider.StreamError(p.cfg.ID, req.Model, 0, provider.KindServer, msg))
			}
			return
		}
		if ev.PromptFeedback != nil && ev.PromptFeedback.BlockReason != "" {
			blockReason = ev.PromptFeedback.BlockReason
		}
		if u := ev.UsageMetadata; u != nil {
			haveUsage = true
			// candidatesTokenCount excludes thoughts; output is their sum.
			in = val(u.PromptTokenCount) + val(u.ToolUsePromptTokenCount)
			out = val(u.CandidatesTokenCount) + val(u.ThoughtsTokenCount)
			reasoning = val(u.ThoughtsTokenCount)
			// Bellu contract: InputTokens is the total including cache reads
			// (session cost subtracts CacheReadTokens itself), so the cached
			// count is reported alongside, clamped to the input total.
			cacheRead = min(max(val(u.CachedContentTokenCount), 0), max(in, 0))
			if !yield(provider.Usage{InputTokens: in, OutputTokens: out, ReasoningTokens: reasoning, CacheReadTokens: cacheRead}, nil) {
				return
			}
		}
		if len(ev.Candidates) == 0 {
			continue
		}
		cand := ev.Candidates[0]
		if fr := cand.FinishReason; fr != "" && fr != "FINISH_REASON_UNSPECIFIED" {
			finishReason = fr
			if isFailure(fr) {
				kind := provider.KindServer
				if !recoverable[fr] {
					kind = provider.KindInvalidRequest
				}
				yield(nil, provider.NewError(p.cfg.ID, req.Model, 0, kind, "Gemini stopped with "+fr))
				return
			}
		}
		if cand.Content == nil {
			continue
		}
		for _, pt := range cand.Content.Parts {
			switch {
			case pt.FunctionCall != nil:
				fc := pt.FunctionCall
				id := fc.ID
				if id == "" || seenIDs[id] {
					id = newCallID()
				}
				seenIDs[id] = true
				args := bytes.TrimSpace(fc.Args)
				if len(args) == 0 || string(args) == "null" {
					args = []byte("{}")
				}
				sawToolCalls = true
				if !yield(provider.ToolCall{ID: id, Name: fc.Name, Arguments: append([]byte(nil), args...)}, nil) {
					return
				}
			case pt.Text != "" && pt.Thought:
				if !yield(provider.ReasoningDelta{Text: pt.Text}, nil) {
					return
				}
			case pt.Text != "":
				if !yield(provider.TextDelta{Text: pt.Text}, nil) {
					return
				}
			}
		}
	}
	if ctx.Err() != nil {
		yield(nil, ctx.Err())
		return
	}
	if finishReason == "" && blockReason == "" && !haveUsage {
		yield(nil, provider.Dropped(p.cfg.ID, req.Model))
		return
	}
	reason := provider.FinishStop
	switch {
	case finishReason == "" && blockReason != "":
		reason = provider.FinishError
	case contentFiltered[finishReason]:
		reason = provider.FinishError
	case finishReason == "MAX_TOKENS":
		reason = provider.FinishLength
	case finishReason != "" && finishReason != "STOP":
		// OTHER and reasons newer than this adapter.
		reason = provider.FinishUnknown
	case sawToolCalls:
		reason = provider.FinishToolCalls
	}
	yield(provider.Finish{Reason: reason, InputTokens: in, OutputTokens: out, ReasoningTokens: reasoning, CacheReadTokens: cacheRead}, nil)
}

var contentFiltered = map[string]bool{
	"IMAGE_SAFETY": true, "RECITATION": true, "SAFETY": true, "BLOCKLIST": true,
	"PROHIBITED_CONTENT": true, "SPII": true, "MODEL_ARMOR": true,
	"IMAGE_PROHIBITED_CONTENT": true, "IMAGE_RECITATION": true, "LANGUAGE": true,
}

// recoverable failures are worth retrying; the reference marks them
// "incomplete-stream".
var recoverable = map[string]bool{
	"MALFORMED_RESPONSE": true, "MALFORMED_FUNCTION_CALL": true, "UNEXPECTED_TOOL_CALL": true,
}

func isFailure(fr string) bool {
	switch fr {
	case "MALFORMED_FUNCTION_CALL", "UNEXPECTED_TOOL_CALL", "NO_IMAGE",
		"TOO_MANY_TOOL_CALLS", "MISSING_THOUGHT_SIGNATURE", "MALFORMED_RESPONSE":
		return true
	}
	return false
}

// newCallID makes a unique id for calls Gemini sent without one.
func newCallID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "tool_" + hex.EncodeToString(b[:])
}

// legacyToolMediaModel reports Gemini 2.5 model ids.
func legacyToolMediaModel(model string) bool {
	return legacyMediaRE.MatchString(model)
}

var legacyMediaRE = regexp.MustCompile(`(?i)gemini-2[.-]5(?:[.-]|$)`)
