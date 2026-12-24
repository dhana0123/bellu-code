// Package bedrock streams the Amazon Bedrock Converse API (ConverseStream)
// through aws-sdk-go-v2 with the AWS default credential chain.
package bedrock

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"iter"
	"log/slog"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/smithy-go"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/variant"
)

const (
	// ID is the provider id.
	ID = "amazon-bedrock"
	// DefaultRegion is used when neither Config nor the environment names one.
	DefaultRegion = "us-east-1"
	// ThinkingBindingBeta is required by Bedrock when block_binding is sent.
	ThinkingBindingBeta = "thinking-binding-controls-2026-08-01"

	minThinkingBudget = 1024
)

// Config configures one adapter instance.
type Config struct {
	ID           string                  // defaults to ID
	Region       string                  // defaults to AWS_REGION, AWS_DEFAULT_REGION, the profile region, then us-east-1
	Profile      string                  // shared config profile for the default credential chain
	Credentials  aws.CredentialsProvider // static or custom credentials; nil uses the default chain
	BaseEndpoint string                  // overrides https://bedrock-runtime.<region>.amazonaws.com
	Options      map[string]any          // default provider options, overridden by Request.Options
	IdleTimeout  time.Duration           // 0 uses provider.DefaultStreamIdleTimeout
	HTTPClient   aws.HTTPClient
}

// Provider is the Amazon Bedrock Converse provider.
type Provider struct {
	cfg Config

	mu     sync.Mutex
	client *bedrockruntime.Client
}

// New returns a provider for cfg. AWS configuration loads on first use.
func New(cfg Config) *Provider {
	if cfg.ID == "" {
		cfg.ID = ID
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = provider.DefaultStreamIdleTimeout
	}
	return &Provider{cfg: cfg}
}

func (p *Provider) ID() string { return p.cfg.ID }

// NeedsCredentials is true: requests are signed with AWS credentials.
func (p *Provider) NeedsCredentials() bool { return true }

// Stream sends req and yields parts in arrival order, ending with one Finish.
func (p *Provider) Stream(ctx context.Context, req provider.Request) iter.Seq2[provider.Part, error] {
	return func(yield func(provider.Part, error) bool) { p.stream(ctx, req, yield) }
}

func (p *Provider) invalid(req provider.Request, msg string) error {
	return provider.NewError(p.cfg.ID, req.Model, 0, provider.KindInvalidRequest, msg)
}

func (p *Provider) getClient(ctx context.Context) (*bedrockruntime.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		return p.client, nil
	}
	opts := []func(*config.LoadOptions) error{config.WithRetryMaxAttempts(1)} // the caller owns retries
	if p.cfg.Region != "" {
		opts = append(opts, config.WithRegion(p.cfg.Region))
	}
	if p.cfg.Profile != "" {
		opts = append(opts, config.WithSharedConfigProfile(p.cfg.Profile))
	}
	if p.cfg.Credentials != nil {
		opts = append(opts, config.WithCredentialsProvider(p.cfg.Credentials))
	}
	if p.cfg.HTTPClient != nil {
		opts = append(opts, config.WithHTTPClient(p.cfg.HTTPClient))
	}
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, err
	}
	if cfg.Region == "" {
		if r := os.Getenv("AWS_DEFAULT_REGION"); r != "" {
			cfg.Region = r
		} else {
			cfg.Region = DefaultRegion
		}
	}
	p.client = bedrockruntime.NewFromConfig(cfg, func(o *bedrockruntime.Options) {
		if p.cfg.BaseEndpoint != "" {
			o.BaseEndpoint = aws.String(p.cfg.BaseEndpoint)
		}
	})
	return p.client, nil
}

func (p *Provider) stream(ctx context.Context, req provider.Request, yield func(provider.Part, error) bool) {
	in, sent, err := p.build(req)
	if sent {
		// Every typed error of a request that carried mapped reasoning
		// options is marked so the caller can retry without them (Req 4.1).
		next := yield
		yield = func(part provider.Part, err error) bool {
			var pe *provider.Error
			if errors.As(err, &pe) {
				pe.ReasoningSent = true
			}
			return next(part, err)
		}
	}
	if err != nil {
		yield(nil, p.invalid(req, err.Error()))
		return
	}
	client, err := p.getClient(ctx)
	if err != nil {
		yield(nil, provider.NewError(p.cfg.ID, req.Model, 0, provider.KindAuth, err.Error()))
		return
	}

	// The watchdog cancels the call when nothing arrives for the idle timeout.
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var timedOut atomic.Bool
	timer := time.AfterFunc(p.cfg.IdleTimeout, func() { timedOut.Store(true); cancel() })
	defer timer.Stop()
	fail := func(err error) {
		switch {
		case timedOut.Load():
			yield(nil, provider.NewError(p.cfg.ID, req.Model, 0, provider.KindTimeout,
				"no data received for "+p.cfg.IdleTimeout.String()))
		case ctx.Err() != nil:
			yield(nil, ctx.Err())
		default:
			yield(nil, p.classify(req, err))
		}
	}

	out, err := client.ConverseStream(cctx, in)
	if err != nil {
		fail(err)
		return
	}
	es := out.GetStream()
	defer es.Close()

	var (
		tools        = map[int32]*pendingTool{}
		thinking     = thinkingBlocks{}
		use          provider.Usage
		stopReason   types.StopReason
		stopped      bool
		sawToolCalls bool
	)
	for ev := range es.Events() {
		timer.Reset(p.cfg.IdleTimeout)
		switch e := ev.(type) {
		case *types.ConverseStreamOutputMemberContentBlockStart:
			if tu, ok := e.Value.Start.(*types.ContentBlockStartMemberToolUse); ok && e.Value.ContentBlockIndex != nil {
				tools[*e.Value.ContentBlockIndex] = &pendingTool{id: aws.ToString(tu.Value.ToolUseId), name: aws.ToString(tu.Value.Name)}
			}
		case *types.ConverseStreamOutputMemberContentBlockDelta:
			switch d := e.Value.Delta.(type) {
			case *types.ContentBlockDeltaMemberText:
				if d.Value != "" && !yield(provider.TextDelta{Text: d.Value}, nil) {
					return
				}
			case *types.ContentBlockDeltaMemberReasoningContent:
				switch r := d.Value.(type) {
				case *types.ReasoningContentBlockDeltaMemberText:
					if e.Value.ContentBlockIndex != nil {
						thinking.open(*e.Value.ContentBlockIndex)
					}
					if r.Value != "" && !yield(provider.ReasoningDelta{Text: r.Value}, nil) {
						return
					}
				case *types.ReasoningContentBlockDeltaMemberSignature:
					// A signature with no block index or no text has no block
					// to attach to (Req 4.6).
					if e.Value.ContentBlockIndex == nil || r.Value == "" {
						slog.Warn("bedrock: skipped reasoning event", "type", "signature")
						continue
					}
					thinking.open(*e.Value.ContentBlockIndex).WriteString(r.Value)
				case *types.ReasoningContentBlockDeltaMemberRedactedContent:
					if len(r.Value) == 0 {
						slog.Warn("bedrock: skipped reasoning event", "type", "redactedContent")
						continue
					}
					if !yield(provider.RedactedReasoning{Data: base64.StdEncoding.EncodeToString(r.Value)}, nil) {
						return
					}
				default:
					slog.Warn("bedrock: skipped reasoning event", "type", "unknown")
				}
			case *types.ContentBlockDeltaMemberToolUse:
				// A delta for a block that is not open has nothing to attach to.
				if e.Value.ContentBlockIndex != nil && d.Value.Input != nil {
					if pt := tools[*e.Value.ContentBlockIndex]; pt != nil {
						pt.args.WriteString(*d.Value.Input)
					}
				}
			}
		case *types.ConverseStreamOutputMemberContentBlockStop:
			if e.Value.ContentBlockIndex == nil {
				continue
			}
			// A reasoning block ends with its signature before any part of
			// a later block (Req 5.1, 5.2).
			if sig, ok := thinking.close(*e.Value.ContentBlockIndex); ok {
				if !yield(provider.ReasoningEnd{Signature: sig}, nil) {
					return
				}
			}
			if pt := tools[*e.Value.ContentBlockIndex]; pt != nil {
				delete(tools, *e.Value.ContentBlockIndex)
				sawToolCalls = true
				if !yield(finishTool(pt), nil) {
					return
				}
			}
		case *types.ConverseStreamOutputMemberMessageStop:
			stopped = true
			stopReason = e.Value.StopReason
			if stopReason == types.StopReasonMalformedModelOutput || stopReason == types.StopReasonMalformedToolUse {
				yield(nil, provider.NewError(p.cfg.ID, req.Model, 0, provider.KindServer,
					"Bedrock Converse stopped with "+string(stopReason)))
				return
			}
		case *types.ConverseStreamOutputMemberMetadata:
			if u := e.Value.Usage; u != nil {
				cr, cw := int(aws.ToInt32(u.CacheReadInputTokens)), int(aws.ToInt32(u.CacheWriteInputTokens))
				use = provider.Usage{InputTokens: int(aws.ToInt32(u.InputTokens)) + cr + cw,
					OutputTokens: int(aws.ToInt32(u.OutputTokens)), CacheReadTokens: cr, CacheWriteTokens: cw}
				if !yield(use, nil) {
					return
				}
			}
		}
	}
	if err := es.Err(); err != nil {
		fail(err)
		return
	}
	if !stopped {
		if timedOut.Load() || ctx.Err() != nil {
			fail(nil)
			return
		}
		yield(nil, provider.Dropped(p.cfg.ID, req.Model))
		return
	}
	yield(provider.Finish{Reason: mapReason(stopReason, sawToolCalls), InputTokens: use.InputTokens, OutputTokens: use.OutputTokens,
		CacheReadTokens: use.CacheReadTokens, CacheWriteTokens: use.CacheWriteTokens}, nil)
}

// thinkingBlocks holds the signature of each open reasoning block by
// ContentBlockIndex. A block opens at its first reasoning text or signature.
type thinkingBlocks map[int32]*strings.Builder

func (t thinkingBlocks) open(i int32) *strings.Builder {
	sb := t[i]
	if sb == nil {
		sb = &strings.Builder{}
		t[i] = sb
	}
	return sb
}

// close removes block i and returns its signature, or false when i is not
// an open reasoning block.
func (t thinkingBlocks) close(i int32) (string, bool) {
	sb, ok := t[i]
	if !ok {
		return "", false
	}
	delete(t, i)
	return sb.String(), true
}

type pendingTool struct {
	id, name string
	args     strings.Builder
}

func finishTool(pt *pendingTool) provider.ToolCall {
	args := pt.args.String()
	if strings.TrimSpace(args) == "" {
		args = "{}"
	}
	return provider.ToolCall{ID: pt.id, Name: pt.name, Arguments: []byte(args)}
}

func mapReason(r types.StopReason, sawToolCalls bool) provider.FinishReason {
	switch r {
	case types.StopReasonToolUse:
		return provider.FinishToolCalls
	case types.StopReasonMaxTokens, types.StopReasonModelContextWindowExceeded:
		return provider.FinishLength
	case types.StopReasonContentFiltered, types.StopReasonGuardrailIntervened:
		return provider.FinishError
	case types.StopReasonEndTurn, types.StopReasonStopSequence, "":
		if sawToolCalls {
			return provider.FinishToolCalls
		}
		return provider.FinishStop
	}
	return provider.FinishUnknown
}

// classify maps an SDK or stream-exception error to a typed provider error.
func (p *Provider) classify(req provider.Request, err error) error {
	var pe *provider.Error
	if errors.As(err, &pe) {
		return pe
	}
	var re *awshttp.ResponseError
	if errors.As(err, &re) && re.HTTPStatusCode() != 0 {
		var ae smithy.APIError
		msg := err.Error()
		if errors.As(err, &ae) && ae.ErrorMessage() != "" {
			msg = ae.ErrorCode() + ": " + ae.ErrorMessage()
		}
		return provider.FromStatus(p.cfg.ID, req.Model, re.HTTPStatusCode(), msg)
	}
	var ae smithy.APIError
	if errors.As(err, &ae) {
		msg := ae.ErrorCode() + ": " + ae.ErrorMessage()
		switch ae.ErrorCode() {
		case "ThrottlingException", "ServiceQuotaExceededException":
			return provider.NewError(p.cfg.ID, req.Model, 429, provider.KindRateLimit, msg)
		case "ModelTimeoutException":
			return provider.NewError(p.cfg.ID, req.Model, 0, provider.KindTimeout, msg)
		case "AccessDeniedException", "UnrecognizedClientException", "ExpiredTokenException":
			return provider.NewError(p.cfg.ID, req.Model, 0, provider.KindAuth, msg)
		case "ResourceNotFoundException":
			return provider.NewError(p.cfg.ID, req.Model, 0, provider.KindUnknownModel, msg)
		case "ValidationException":
			return provider.StreamError(p.cfg.ID, req.Model, 0, provider.KindInvalidRequest, msg)
		}
		return provider.StreamError(p.cfg.ID, req.Model, 0, provider.KindServer, msg)
	}
	return provider.FromTransport(p.cfg.ID, req.Model, err)
}

// ---- request ----

var badNameChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// toolName keeps replayed names inside what Converse accepts.
func toolName(name string) string {
	n := badNameChars.ReplaceAllString(name, "_")
	if len(n) > 64 {
		n = n[:64]
	}
	if n == "" {
		return "_"
	}
	return n
}

var mistralValidID = regexp.MustCompile(`^[A-Za-z0-9]{9}$`)

// mistralHash is the 9-character base36 id used for Mistral tool call ids.
func mistralHash(value string) string {
	h := func(seed uint32) string {
		r := seed
		for _, c := range value {
			unit := utf16.Encode([]rune{c})[0]
			r = (r ^ uint32(unit)) * 16777619
		}
		return strconv.FormatUint(uint64(r), 36)
	}
	pad := func(s string) string {
		for len(s) < 7 {
			s = "0" + s
		}
		return s
	}
	s := pad(h(2166136261)) + pad(h(2246822519))
	return s[len(s)-9:]
}

// idNormalizer returns identity for most models. Mistral rejects replayed
// ids that are not nine alphanumerics, so those are rewritten stably.
func idNormalizer(model string, req provider.Request) func(string) string {
	if !strings.Contains(model, "mistral.") {
		return func(id string) string { return id }
	}
	used := map[string]bool{}
	for _, m := range req.Messages {
		for _, tc := range m.ToolCalls {
			if mistralValidID.MatchString(tc.ID) {
				used[tc.ID] = true
			}
		}
		if mistralValidID.MatchString(m.ToolCallID) {
			used[m.ToolCallID] = true
		}
	}
	seen := map[string]string{}
	return func(id string) string {
		if mistralValidID.MatchString(id) {
			return id
		}
		if v, ok := seen[id]; ok {
			return v
		}
		attempt := 0
		cand := mistralHash(id)
		for used[cand] {
			attempt++
			cand = mistralHash(id + ":" + strconv.Itoa(attempt))
		}
		used[cand] = true
		seen[id] = cand
		return cand
	}
}

// removeEmptyKeys drops "" object keys, which Converse rejects in tool input.
func removeEmptyKeys(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = removeEmptyKeys(x)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			if k != "" {
				out[k] = removeEmptyKeys(x)
			}
		}
		return out
	}
	return v
}

// imageFormat maps an image media type to the Converse image format.
func imageFormat(mediaType string) (types.ImageFormat, bool) {
	switch strings.ToLower(mediaType) {
	case "image/png":
		return types.ImageFormatPng, true
	case "image/jpeg", "image/jpg":
		return types.ImageFormatJpeg, true
	case "image/gif":
		return types.ImageFormatGif, true
	case "image/webp":
		return types.ImageFormatWebp, true
	}
	return "", false
}

func lastUser(msgs []types.Message) *types.Message {
	if n := len(msgs); n > 0 && msgs[n-1].Role == types.ConversationRoleUser {
		return &msgs[n-1]
	}
	return nil
}

// addUser appends blocks to the previous user message, or starts a new one.
func addUser(msgs []types.Message, blocks ...types.ContentBlock) []types.Message {
	if len(blocks) == 0 {
		return msgs
	}
	if u := lastUser(msgs); u != nil {
		u.Content = append(u.Content, blocks...)
		return msgs
	}
	return append(msgs, types.Message{Role: types.ConversationRoleUser, Content: blocks})
}

func (p *Provider) buildInput(req provider.Request) (*bedrockruntime.ConverseStreamInput, error) {
	in, _, err := p.build(req)
	return in, err
}

// build returns the Converse input and whether the Reasoning_Mapper wrote
// reasoning options into it.
func (p *Provider) build(req provider.Request) (*bedrockruntime.ConverseStreamInput, bool, error) {
	opts := map[string]any{}
	for k, v := range p.cfg.Options {
		opts[k] = v
	}
	for k, v := range req.Options {
		opts[k] = v
	}
	in := &bedrockruntime.ConverseStreamInput{ModelId: aws.String(req.Model)}
	normID := idNormalizer(req.Model, req)

	for _, s := range req.System {
		if s != "" {
			in.System = append(in.System, &types.SystemContentBlockMemberText{Value: s})
		}
	}

	effort, _ := opts["effort"].(string)
	maxOut := req.MaxOut

	// The selected variant supplies the reasoning fields. Anthropic budgets
	// need a positive output limit, so an unset limit counts as 32000 here.
	info := variant.InfoFor(req, variant.PkgBedrock)
	info.OutputLimit = maxOut
	if info.OutputLimit <= 0 {
		info.OutputLimit = 32000
	}
	var vextra map[string]any
	picked := false
	if v, ok := variant.Select(info, req.Reasoning); ok {
		picked = true
		vextra, _ = variant.BedrockWire(v)
	}
	sent := len(vextra) > 0
	if isNova2(req.Model) && (effort == "high" || reasoningEffortHigh(opts) || variantEffortHigh(vextra)) {
		maxOut = 0 // Nova 2 rejects maxTokens at high reasoning effort
	}
	inf := &types.InferenceConfiguration{}
	has := false
	if maxOut > 0 {
		inf.MaxTokens = aws.Int32(int32(min(maxOut, math.MaxInt32)))
		has = true
	}
	if t, ok := number(opts["temperature"]); ok {
		inf.Temperature = aws.Float32(float32(t))
		has = true
	}
	if t, ok := number(opts["topP"]); ok {
		inf.TopP = aws.Float32(float32(t))
		has = true
	}
	if has {
		in.InferenceConfig = inf
	}

	extra := map[string]any{}
	if t, ok := number(opts["topK"]); ok {
		extra["top_k"] = int(t)
	}
	for k, v := range vextra {
		extra[k] = v
	}
	// A variant's thinking replaces the caller's thinking option. A caller
	// effort option applies only when no variant was selected.
	var thinking map[string]any
	if vt, ok := vextra["thinking"]; ok {
		thinking = thinkingFields(vt, maxOut)
	} else {
		thinking = thinkingFields(opts["thinking"], maxOut)
		if thinking == nil && !picked && effort != "" && supportsAdaptive(req.Model) {
			thinking = map[string]any{"type": "adaptive"}
		}
	}
	thinking = applyBindingDefault(req.Model, thinking)
	if thinking != nil {
		extra["thinking"] = thinking
	}
	if effort != "" && !picked {
		for k, v := range effortFields(req.Model, effort) {
			extra[k] = v
		}
	}
	if thinking != nil && thinking["block_binding"] != nil {
		extra["anthropic_beta"] = []string{ThinkingBindingBeta}
	}
	if len(extra) > 0 {
		in.AdditionalModelRequestFields = document.NewLazyDocument(extra)
	}
	// Stored reasoning blocks are replayed only to Anthropic models when
	// this request sends thinking from the mapped effort (Req 6.6, 6.7).
	thinkingOn := sent && thinking != nil && (thinking["type"] == "enabled" || thinking["type"] == "adaptive")

	var msgs []types.Message
	// Models other than Claude and Nova get tool images beside the result,
	// after the parallel results (bedrock-converse.ts keepToolImagesInline).
	hoistImages := !strings.Contains(req.Model, "anthropic.claude-") && !strings.Contains(req.Model, "amazon.nova-")
	var pendingImages []types.ContentBlock
	flushImages := func() {
		if len(pendingImages) > 0 && len(msgs) > 0 && msgs[len(msgs)-1].Role == types.ConversationRoleUser {
			msgs[len(msgs)-1].Content = append(msgs[len(msgs)-1].Content, pendingImages...)
		}
		pendingImages = nil
	}
	for _, m := range req.Messages {
		if m.Role != provider.RoleToolResult {
			flushImages()
		}
		switch m.Role {
		case provider.RoleAssistant:
			var content []types.ContentBlock
			if thinkingOn && hasReasoningBlocks(m.Blocks) {
				content = replayBlocks(m.Blocks, normID)
			} else {
				if strings.TrimSpace(m.Text) != "" {
					content = append(content, &types.ContentBlockMemberText{Value: m.Text})
				}
				for _, tc := range m.ToolCalls {
					content = append(content, toolUse(tc, normID))
				}
			}
			if len(content) > 0 {
				msgs = append(msgs, types.Message{Role: types.ConversationRoleAssistant, Content: content})
			}
		case provider.RoleToolResult:
			text := m.Text
			if strings.TrimSpace(text) == "" {
				text = "(no output)" // Converse rejects blank text blocks
			}
			status := types.ToolResultStatusSuccess
			if m.IsError {
				status = types.ToolResultStatusError
			}
			trContent := []types.ToolResultContentBlock{&types.ToolResultContentBlockMemberText{Value: text}}
			for _, im := range m.ToolImages {
				f, ok := imageFormat(im.MediaType)
				if !ok {
					continue
				}
				if hoistImages {
					pendingImages = append(pendingImages, &types.ContentBlockMemberImage{Value: types.ImageBlock{
						Format: f, Source: &types.ImageSourceMemberBytes{Value: im.Data}}})
					continue
				}
				trContent = append(trContent, &types.ToolResultContentBlockMemberImage{Value: types.ImageBlock{
					Format: f, Source: &types.ImageSourceMemberBytes{Value: im.Data}}})
			}
			msgs = addUser(msgs, &types.ContentBlockMemberToolResult{Value: types.ToolResultBlock{
				ToolUseId: aws.String(normID(m.ToolCallID)),
				Status:    status,
				Content:   trContent,
			}})
		default:
			var blocks []types.ContentBlock
			for _, im := range m.Images {
				if f, ok := imageFormat(im.MediaType); ok {
					blocks = append(blocks, &types.ContentBlockMemberImage{Value: types.ImageBlock{
						Format: f, Source: &types.ImageSourceMemberBytes{Value: im.Data}}})
				}
			}
			if strings.TrimSpace(m.Text) != "" {
				blocks = append(blocks, &types.ContentBlockMemberText{Value: m.Text})
			}
			msgs = addUser(msgs, blocks...)
		}
	}
	flushImages()
	marks := req.Cache.Marks(len(req.Tools), len(in.System), len(msgs))
	point, cacheOK := cachePointFor(req.Model, req.Cache)
	if !cacheOK {
		marks = provider.CacheMarks{}
	}
	if len(marks.System) > 0 {
		sys := make([]types.SystemContentBlock, 0, len(in.System)+len(marks.System))
		for i, b := range in.System {
			sys = append(sys, b)
			if marks.HasSystem(i) {
				sys = append(sys, &types.SystemContentBlockMemberCachePoint{Value: point})
			}
		}
		in.System = sys
	}
	for _, i := range marks.Messages {
		msgs[i].Content = append(msgs[i].Content, &types.ContentBlockMemberCachePoint{Value: point})
	}
	in.Messages = msgs

	// Converse has no "none" tool choice: with ToolChoiceNone the tools are
	// still sent, no choice is set, and the caller's wrap-up text asks the
	// model not to call them.
	if len(req.Tools) > 0 {
		tc := &types.ToolConfiguration{}
		for _, t := range req.Tools {
			schema := t.Schema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			spec := types.ToolSpecification{
				Name:        aws.String(t.Name),
				InputSchema: &types.ToolInputSchemaMemberJson{Value: document.NewLazyDocument(schema)},
			}
			if strings.TrimSpace(t.Description) != "" {
				spec.Description = aws.String(t.Description)
			}
			tc.Tools = append(tc.Tools, &types.ToolMemberToolSpec{Value: spec})
		}
		if marks.Tool {
			tc.Tools = append(tc.Tools, &types.ToolMemberCachePoint{Value: point})
		}
		in.ToolConfig = tc
	}

	if st, ok := opts["serviceTier"].(string); ok && st != "" {
		in.ServiceTier = &types.ServiceTier{Type: types.ServiceTierType(st)}
	}
	if g, ok := opts["guardrail"].(map[string]any); ok {
		id, _ := g["identifier"].(string)
		ver, _ := g["version"].(string)
		if id == "" || ver == "" {
			return nil, sent, errors.New("guardrail option needs identifier and version")
		}
		gc := &types.GuardrailStreamConfiguration{GuardrailIdentifier: aws.String(id), GuardrailVersion: aws.String(ver)}
		if s, _ := g["trace"].(string); s != "" {
			gc.Trace = types.GuardrailTrace(s)
		}
		if s, _ := g["streamProcessingMode"].(string); s != "" {
			gc.StreamProcessingMode = types.GuardrailStreamProcessingMode(s)
		}
		in.GuardrailConfig = gc
	}
	switch rm := opts["requestMetadata"].(type) {
	case map[string]string:
		in.RequestMetadata = rm
	case map[string]any:
		in.RequestMetadata = map[string]string{}
		for k, v := range rm {
			if s, ok := v.(string); ok {
				in.RequestMetadata[k] = s
			}
		}
	}
	return in, sent, nil
}

func toolUse(tc provider.ToolCall, normID func(string) string) types.ContentBlock {
	var input any = map[string]any{}
	if len(bytes.TrimSpace(tc.Arguments)) > 0 {
		var v any
		if json.Unmarshal(tc.Arguments, &v) == nil && v != nil {
			input = v
		}
	}
	return &types.ContentBlockMemberToolUse{Value: types.ToolUseBlock{
		ToolUseId: aws.String(normID(tc.ID)),
		Name:      aws.String(toolName(tc.Name)),
		Input:     document.NewLazyDocument(removeEmptyKeys(input)),
	}}
}

// hasReasoningBlocks reports whether bs holds a thinking or redacted block.
func hasReasoningBlocks(bs []provider.Block) bool {
	for _, b := range bs {
		if b.Kind == provider.BlockThinking || b.Kind == provider.BlockRedacted {
			return true
		}
	}
	return false
}

// replayBlocks is the assistant content from bs in stored order, reasoning
// text and signature byte for byte and redacted content decoded from base64
// (Req 6.1-6.3). Unsigned thinking, blank text and redacted data that does
// not decode are left out; content with no text or tool use block is nil,
// so the message is dropped (Req 6.4, 6.8).
func replayBlocks(bs []provider.Block, normID func(string) string) []types.ContentBlock {
	var content []types.ContentBlock
	visible := false
	for _, b := range bs {
		switch b.Kind {
		case provider.BlockThinking:
			if b.Signature != "" {
				content = append(content, &types.ContentBlockMemberReasoningContent{
					Value: &types.ReasoningContentBlockMemberReasoningText{Value: types.ReasoningTextBlock{
						Text: aws.String(b.Text), Signature: aws.String(b.Signature)}}})
			}
		case provider.BlockRedacted:
			if raw, err := base64.StdEncoding.DecodeString(b.Data); err == nil && len(raw) > 0 {
				content = append(content, &types.ContentBlockMemberReasoningContent{
					Value: &types.ReasoningContentBlockMemberRedactedContent{Value: raw}})
			}
		case provider.BlockText:
			if strings.TrimSpace(b.Text) != "" {
				content = append(content, &types.ContentBlockMemberText{Value: b.Text})
				visible = true
			}
		case provider.BlockToolUse:
			if b.Call != nil {
				content = append(content, toolUse(*b.Call, normID))
				visible = true
			}
		}
	}
	if !visible {
		return nil
	}
	return content
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

var nova2 = regexp.MustCompile(`\bamazon\.nova-2-`)

func isNova2(model string) bool { return nova2.MatchString(model) }

// variantEffortHigh reports a Nova 2 reasoningConfig at high effort in the
// fields of the selected variant.
func variantEffortHigh(extra map[string]any) bool {
	rc, _ := extra["reasoningConfig"].(map[string]any)
	return rc["maxReasoningEffort"] == "high"
}

// reasoningEffortHigh reports a caller-supplied reasoningConfig at high effort.
func reasoningEffortHigh(opts map[string]any) bool {
	f, _ := opts["additionalModelRequestFields"].(map[string]any)
	rc, _ := f["reasoningConfig"].(map[string]any)
	return rc["maxReasoningEffort"] == "high"
}

var claudeRe = regexp.MustCompile(`(?:^|[./])claude-([a-z]+)-(\d+)(?:[.-](\d{1,2}))?(?:$|[-:@])`)

// claudeVersion parses the Claude major and minor version from a model id.
func claudeVersion(id string) (major, minor int, ok bool) {
	m := claudeRe.FindStringSubmatch(strings.ToLower(id))
	if m == nil {
		return 0, 0, false
	}
	major, _ = strconv.Atoi(m[2])
	if m[3] != "" {
		minor, _ = strconv.Atoi(m[3])
	}
	return major, minor, true
}

// supportsAdaptive is true for Claude 4.6 and later, which pair effort with adaptive thinking.
func supportsAdaptive(model string) bool {
	major, minor, ok := claudeVersion(model)
	return ok && (major > 4 || (major == 4 && minor >= 6))
}

// supportsBinding is true for Claude 5.1 and later (thinking block binding).
func supportsBinding(model string) bool {
	major, minor, ok := claudeVersion(model)
	return ok && (major > 5 || (major == 5 && minor >= 1))
}

// effortFields sends effort in the field each model family reads.
func effortFields(model, effort string) map[string]any {
	switch {
	case strings.Contains(model, "anthropic"):
		return map[string]any{"output_config": map[string]any{"effort": effort}}
	case strings.Contains(model, "openai.gpt-oss"):
		return map[string]any{"reasoning_effort": effort}
	case strings.Contains(model, "openai.") || strings.Contains(model, "xai."):
		return map[string]any{"reasoning": map[string]any{"effort": effort}}
	}
	return map[string]any{"reasoningConfig": map[string]any{"type": "enabled", "maxReasoningEffort": effort}}
}

// thinkingFields converts the thinking option to the wire form. An enabled
// budget is kept at least 1024 and below maxTokens.
func thinkingFields(t any, maxTokens int) map[string]any {
	m, ok := t.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for k, v := range m {
		if k != "budgetTokens" && k != "budget_tokens" {
			out[k] = v
		}
	}
	if m["type"] == "enabled" {
		raw, has := m["budgetTokens"]
		if !has {
			raw = m["budget_tokens"]
		}
		budget := minThinkingBudget
		if n, ok := number(raw); ok {
			budget = int(n)
		}
		if maxTokens > 0 && budget >= maxTokens {
			budget = maxTokens - 1
		}
		if budget < minThinkingBudget {
			budget = minThinkingBudget
		}
		out["budget_tokens"] = budget
	}
	return out
}

// applyBindingDefault asks Bedrock to drop thinking blocks whose signed
// prefix changed, for Claude 5.1 and later.
func applyBindingDefault(model string, thinking map[string]any) map[string]any {
	if (thinking != nil && thinking["type"] == "disabled") || !supportsBinding(model) {
		return thinking
	}
	out := map[string]any{"type": "adaptive"}
	for k, v := range thinking {
		out[k] = v
	}
	out["block_binding"] = map[string]any{"prefix_mismatch_behavior": "drop_block"}
	return out
}
