# Design Document: reasoning-timeline-parity

## Overview

This design covers the two parts of [requirements.md](./requirements.md).

**Part A (Requirements 1–7)** makes model reasoning work end to end. The Composer gets a per-model Reasoning_Effort picker (`off`, `low`, `medium`, `high`). The effort travels with the prompt (`reasoning_effort` in the request body), is recorded on the user message and the Inbox item, and reaches the provider as a typed field `provider.Request.Reasoning`. Each Provider_Adapter turns that field into its native request options through one shared pure package, `internal/core/provider/reasoning` (the Reasoning_Mapper). The Anthropic and Bedrock adapters also capture thinking signatures and redacted thinking blocks. The agent stores them in a new `part.secret` column that is never published or returned by the API, and replays them to the same provider and model on later requests.

**Part B (Requirements 8–14)** replaces `session/logic/timeline-prefs.ts` with a Timeline_Settings_Store (`session/logic/timeline-settings.ts`) that holds the old app's timeline detail model (presets, per-category Placement and Details), the per-turn changed-files toggle, the background activity position and the timeline width. The data lives in localStorage under `bellu.timeline.v1`. The Row_Builder in `session/logic/rows.ts` takes a Timeline_Detail and becomes the single place that decides what shows, what groups and what hides.

### Key design decisions

| # | Decision | Rationale |
|---|---|---|
| D1 | Effort is a typed field `provider.Request.Reasoning`, mapped inside each adapter by `provider/reasoning`, instead of being turned into `Request.Options` in the agent. | Wrappers (`azure`, `copilot`, `openrouter`, `xai`, `bellu`, `local`) build on `openaicompat` or `openai` and forward the `Request` unchanged. Mapping inside the adapter gives them the right wire form with no family lookup in the agent. The adapter also knows `max_tokens`, which the Anthropic and Google clamps need. |
| D2 | The capability gate (Req 3.1) runs in the agent on every step, from a new `ResolvedModel.Reasoning` flag. | `TurnResolve` already re-resolves the model per step. A step whose model is not a Reasoning_Capable_Model sends `Reasoning == ""`, so adapters produce exactly the bytes they produce today. |
| D3 | Thinking signatures and redacted data are stored in a new `part.secret` column, typed as `session.PartSecret` with `json:"-"`. | `Store.UpsertPart` publishes the whole `Part` as `message.part.updated`, and the message routes return `Part` as JSON. A `json:"-"` field keeps the secrets out of both with no filtering code (Req 5.10). The agent reads them through `Store.Messages`. |
| D4 | A new part type `notice` records the reasoning-off notice (Req 4.3). | No part type fits today. `appendAssistant` already ignores unknown types, so notices never reach the model. |
| D5 | Synthetic user messages get a `notice` metadata column (`source`, `state`). | The Row_Builder must tell subagent outcomes from other synthetic messages and spot failures (Req 10.12, 10.13). Parsing the text of `backgroundNotice` would be fragile. |
| D6 | The wrap-up step (agent step limit reached) is sent with reasoning off. | Anthropic does not accept an assistant prefill while thinking is on, and the wrap-up step ends with a prefilled assistant message (`textWrapUp`). Sending it with reasoning would always hit the Req 4.1 fallback and add a misleading notice. **This narrows Req 2/3 for that one step; see Open questions.** |
| D7 | A steer prompt that joins a running turn records its own effort on its user message but does not change the running turn's effort. | Req 4.4 fixes the effort for the rest of a turn after a fallback; keeping it fixed in general gives one rule. The next turn uses the latest recorded effort. |
| D8 | Bedrock captures and replays signatures and redacted content too. | Req 6.1 and 6.2 replay for Bedrock Anthropic, which needs the Bedrock stream to capture them. Req 5 names only the Anthropic adapter. **This extends Req 5.1–5.4 to Bedrock; see Open questions.** |
| D9 | Adapters emit a new `provider.ReasoningEnd{Signature}` part at the end of every thinking block. | It marks block boundaries, so back-to-back thinking blocks become separate Reasoning_Parts (Req 5.8), and it carries the signature (Req 5.2). |
| D10 | `provider.Error` gets `ReasoningSent bool` (`json:"-"`), set by an adapter when the failed request body carried reasoning options it produced. | Req 4.1 retries only "a request that carried reasoning options". Only the adapter knows if the Anthropic budget was omitted (Req 3.4). |

### Research notes

- Anthropic: thinking blocks carry a signature tied to the conversation so far. Earlier assistant content, including `thinking` and `redacted_thinking` blocks, must be passed back unchanged on follow-up requests in a tool loop ([Extended thinking with tool use](https://platform.claude.com/cookbook/extended-thinking-extended-thinking-with-tool-use), [Thinking in tool and multi-turn workflows](https://platform.claude.com/docs/en/build-with-claude/thinking-tool-workflows)). Thinking blocks in the latest assistant message cannot be modified, and interleaved thinking can produce several blocks per message ([anthropics/claude-code#63269](https://github.com/anthropics/claude-code/issues/63269)). This is why each block becomes its own Reasoning_Part and is replayed byte for byte in stored order.
- Bedrock: thinking blocks are only strictly needed when tools are used, and the API strips them from earlier turns otherwise ([AWS Bedrock thinking encryption](https://docs.aws.amazon.com/jp_jp/bedrock/latest/userguide/claude-messages-thinking-encryption.md)). The existing `applyBindingDefault` in `bedrock.go` already asks Claude 5.1+ to drop blocks whose signed prefix changed.
- Existing code: `anthropic.fitThinking` (min 1024, below `max_tokens`), `google.fitThinking` (min 512, below the output limit when known), `bedrock.thinkingFields` (min 1024), the OpenAI Responses folding of `reasoning_effort`/`reasoning_summary` into `reasoning` (`openai.go:163-179`), and the reasoning deltas in `openai.go:390` and `openaicompat.go:299-300` already exist. This design reuses them.
- Test libraries: `go.mod` already requires `pgregory.net/rapid v1.3.0` (used in `session/roundtrip_property_test.go` and others). `web/packages/app/package.json` already has `fast-check ^4.1.1` and `vitest ^3.2.4`. No new test dependency is needed.
- Old app width values (`bellucode/packages/ui/src/styles/tailwind/index.css`): focused 488px, default 744px, wide 1000px.

## Architecture

```mermaid
flowchart LR
  subgraph Web["web/packages/app"]
    Picks["composer/logic/picks.ts<br/>effort per provider/model"]
    Opts["composer/options.tsx<br/>EffortPicker, effort()"]
    Comp["session/composer.tsx<br/>submit + reasoning_effort"]
    TSS["session/logic/timeline-settings.ts<br/>bellu.timeline.v1"]
    Rows["session/logic/rows.ts<br/>Row_Builder(detail)"]
    TL["session/timeline.tsx<br/>ThoughtBlock, ToolGroup,<br/>ChangedFilesRow"]
    App["settings/appearance.tsx<br/>Timeline section"]
  end
  subgraph Core["internal/core"]
    API["httpapi<br/>PromptRequest.reasoning_effort<br/>validate + record"]
    Inbox["session.InboxItem<br/>reasoning_effort"]
    Runner["agent.Runner / turn<br/>StepEffort, fallback"]
    Build["agent.BuildRequest<br/>Message.Blocks replay"]
    Store["session.Store<br/>message.reasoning_effort<br/>part.secret"]
    Map["provider/reasoning<br/>Reasoning_Mapper"]
    Ad["Provider_Adapters<br/>anthropic, openai, openaicompat,<br/>google, bedrock"]
  end
  Picks <--> Opts --> Comp -->|POST prompt| API --> Inbox --> Runner
  Runner --> Build --> Ad
  Ad --> Map
  Ad -->|ReasoningDelta / ReasoningEnd / RedactedReasoning| Runner
  Runner -->|UpsertPart data + secret| Store
  Store -->|message.part.updated without secret| TL
  Runner -->|reasoning.delta| TL
  TSS --> Rows --> TL
  TSS <--> App
```

### Prompt-to-provider sequence (Anthropic, tool loop)

```mermaid
sequenceDiagram
  participant C as Composer
  participant H as httpapi.submitPrompt
  participant R as agent.Runner/turn
  participant B as BuildRequest
  participant A as anthropic adapter
  participant S as session.Store
  C->>H: prompt {text, model, reasoning_effort: "high"}
  H->>H: ParseEffort, capable? -> effort "high"
  H->>R: Submit(PromptInput{Reasoning: high})
  R->>S: Inbox item + user message (reasoning_effort=high)
  loop each step
    R->>R: Resolve() -> ResolvedModel{Reasoning: true}
    R->>B: history (parts + secrets)
    B-->>R: Request{Reasoning: high, Messages[].Blocks}
    R->>A: Stream(req)
    A->>A: reasoning.Anthropic(high, max_tokens) -> thinking budget
    A-->>R: ReasoningDelta..., ReasoningEnd{sig}, ToolCall...
    R->>S: UpsertPart(reasoning, data{text,time_*}, secret{signature})
  end
```

### Reasoning fallback (Req 4)

```mermaid
stateDiagram-v2
  [*] --> WithReasoning
  WithReasoning --> WithReasoning: step ok
  WithReasoning --> Fallback: invalid_request && ReasoningSent && no output
  WithReasoning --> ExistingErrorPath: other error or output seen
  Fallback --> ReasoningOff: record notice, redo step once
  ReasoningOff --> ReasoningOff: remaining steps of turn
  ReasoningOff --> ExistingErrorPath: retry failed
  ReasoningOff --> [*]: turn ends (next turn uses recorded effort)
```

## Components and Interfaces

### Go: `internal/core/provider` (provider.go, errors.go)

```go
// Effort is a Reasoning_Effort. The empty value means "no effort": nothing
// is mapped and adapters behave as before this feature.
type Effort string

const (
	EffortNone   Effort = ""
	EffortOff    Effort = "off"
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
)

// ParseEffort accepts exactly "off", "low", "medium", "high".
func ParseEffort(s string) (Effort, bool)

type Request struct {
	// ... existing fields ...
	// Reasoning is the effort of this request; "" and "off" map to nothing.
	Reasoning Effort
}

type Message struct {
	// ... existing Role, Text, ToolCalls, ToolCallID, IsError, Images ...
	// Blocks is the ordered content of an assistant message: text, tool
	// calls and replayable thinking. Adapters that replay thinking use it
	// when they send thinking; all others keep using Text and ToolCalls.
	Blocks []Block
}

type BlockKind string

const (
	BlockText     BlockKind = "text"
	BlockToolUse  BlockKind = "tool_use"
	BlockThinking BlockKind = "thinking"           // Text + Signature
	BlockRedacted BlockKind = "redacted_thinking"  // Data
)

type Block struct {
	Kind      BlockKind
	Text      string
	Signature string
	Data      string
	Call      *ToolCall // BlockToolUse
}

// ReasoningEnd ends the open thinking block; Signature is empty when the
// block had none.
type ReasoningEnd struct{ Signature string }

// RedactedReasoning is one redacted thinking block, in stream position.
type RedactedReasoning struct{ Data string }

// errors.go: Error gets
//	ReasoningSent bool `json:"-"` // the failed request carried mapped reasoning options
```

`ReasoningEnd` and `RedactedReasoning` implement `isPart()`. Consumers that do not know them (fake provider tests, `streamprop`) ignore them through the default branch of their type switch. The `streamprop` stream property harness gets them added to its generator alphabet.

### Go: `internal/core/provider/reasoning` (new, Reasoning_Mapper)

Pure functions, no I/O. Each returns `nil` when no options apply.

```go
package reasoning

// Active reports e is low, medium or high.
func Active(e provider.Effort) bool

// Unclamped budgets and ranks (Req 3.3, 3.7, 3.9).
var (
	AnthropicBudget = map[provider.Effort]int{provider.EffortLow: 2048, provider.EffortMedium: 8192, provider.EffortHigh: 24576}
	GoogleBudget    = map[provider.Effort]int{provider.EffortLow: 1024, provider.EffortMedium: 8192, provider.EffortHigh: 24576}
)

const (
	MinAnthropicBudget = 1024 // same as anthropic.minThinkingBudget and bedrock.minThinkingBudget
	MinGoogleBudget    = 512  // same as google.minThinkingBudget
)

// Anthropic: {"thinking": {"type": "enabled", "budget_tokens": B}} with
// B = max(1024, min(AnthropicBudget[e], maxTokens-1)); nil when !Active(e)
// or maxTokens <= 1024 (Req 3.3, 3.4).
func Anthropic(e provider.Effort, maxTokens int) map[string]any

// OpenAIResponses: {"reasoning": {"effort": e, "summary": "auto"}} (Req 3.5).
func OpenAIResponses(e provider.Effort) map[string]any

// Compat: {"reasoning_effort": e} (Req 3.6).
func Compat(e provider.Effort) map[string]any

// Google: {"thinkingConfig": {"includeThoughts": true, "thinkingBudget": B}}
// with B = GoogleBudget[e], lowered below maxOut when maxOut > 0, then
// raised to at least 512 (the google.fitThinking rule) (Req 3.7).
func Google(e provider.Effort, maxOut int) map[string]any

// Bedrock: Anthropic(e, maxTokens) when IsBedrockAnthropic(model), else nil
// (Req 3.8, 3.11).
func Bedrock(model string, e provider.Effort, maxTokens int) map[string]any

// IsBedrockAnthropic: the model id contains "anthropic." or parses as a
// Claude id (bedrock.claudeVersion pattern).
func IsBedrockAnthropic(model string) bool

// Merge writes every key of opts into body, replacing same-named keys, and
// returns whether any key was written (Req 3.10).
func Merge(body, opts map[string]any) bool
```

#### Per-provider mapping

| Provider_Adapter (and wrappers) | Effort `low` / `medium` / `high` | `off`, `""`, or not a Reasoning_Capable_Model | Where merged |
|---|---|---|---|
| `anthropic` | `thinking: {type: "enabled", budget_tokens: 2048 / 8192 / 24576}` clamped to `1024 <= B < max_tokens`; omitted when `max_tokens <= 1024` | nothing | `buildBody`, after `cfg.Options` and `req.Options` and before the existing `fitThinking` call (which leaves an already valid budget unchanged) |
| `openai` (Responses) | `reasoning: {effort: low/medium/high, summary: "auto"}` | nothing | `buildBody`, after the existing `reasoning_effort`/`reasoning_summary` folding, replacing the `reasoning` key |
| `openaicompat` (and `azure` chat, `copilot`, `openrouter`, `xai`, `bellu`, `local`) | `reasoning_effort: low/medium/high` | nothing | `buildBody`, after `cfg.Options` and `req.Options` |
| `google` | `generationConfig.thinkingConfig: {includeThoughts: true, thinkingBudget: 1024 / 8192 / 24576}` clamped by the `fitThinking` rule | nothing | `buildBody`, as `body["thinkingConfig"]` before the existing move into `gen` |
| `bedrock`, Anthropic model | `additionalModelRequestFields.thinking` with the Anthropic budgets and clamp | nothing | `buildInput`, as `opts["thinking"]` before `thinkingFields` and `applyBindingDefault` |
| `bedrock`, other model | nothing (Req 3.11) | nothing | none |

Each adapter sets `ReasoningSent = true` on every `*provider.Error` it yields for a request where `reasoning.Merge` wrote at least one key.

### Go: adapter stream changes

**`anthropic/anthropic.go` `parse`**

- `event.ContentBlock` gets `Signature string` and `Data string`. `event.Delta` gets `Thinking *string` and `Signature *string` (pointers so a missing field is detectable).
- State `thinking map[int]*strings.Builder` holds the signature of each open `thinking` block by index.
- `content_block_start` type `thinking`: open the entry and emit the initial `ReasoningDelta` (as today). Type `redacted_thinking`: emit `RedactedReasoning{Data}` when `Data != ""`; else log at warn and skip (Req 4.6). Mark the index in `skip` so its deltas are ignored.
- `content_block_delta` type `thinking_delta`: emit `ReasoningDelta` if `Thinking != nil && *Thinking != ""`. If `Thinking == nil`, log `slog.Warn("anthropic: skipped reasoning event", "type", d.Type)` and continue (Req 4.6). Type `signature_delta`: append `*Signature` to the open entry; if the index has no open `thinking` block or `Signature == nil`, warn and skip.
- `content_block_stop` for an open `thinking` index: emit `ReasoningEnd{Signature: sb.String()}`, then delete the entry, before any later block's part (Req 5.1, 5.2).
- A JSON decode failure of an event whose raw `type` is a reasoning type logs a warning; other undecodable lines stay silently skipped as today.
- `buildBody`: see "Replay" below.

**`bedrock/bedrock.go` `stream`** (D8)

- `ContentBlockDeltaMemberReasoningContent` with `ReasoningContentBlockDeltaMemberSignature`: append to the block's signature by `ContentBlockIndex`. With `ReasoningContentBlockDeltaMemberRedactedContent`: emit `RedactedReasoning{Data: base64.StdEncoding.EncodeToString(v)}`.
- `ContentBlockStop` of an index that had reasoning text or signature: emit `ReasoningEnd{Signature}`.

**`openai/openai.go`**: no stream change. The existing branch at line 390 already meets Req 7.7; a unit test pins it.

**`google/google.go`, `openaicompat/openaicompat.go`**: no stream change. They never emit `ReasoningEnd`; the agent closes their Reasoning_Part at the next non-reasoning part or at step end, as today.

### Go: replay (`agent/request.go`, `anthropic.buildBody`, `bedrock.buildInput`)

`appendAssistant` changes signature to:

```go
func appendAssistant(out []provider.Message, m session.MessageWithParts, providerID, modelID string) []provider.Message
```

- It walks `m.Parts` in ordinal order (the order `Store.Messages` returns) and builds `Blocks` in that order: each non-empty text part as `BlockText`, each tool part as `BlockToolUse`, and, **only when `m.Message.ProviderID == providerID && m.Message.ModelID == modelID`**, each reasoning part with a non-empty `Secret.Signature` as `BlockThinking` (text from `data.text`, unchanged) and each part with `data.redacted == true` and a non-empty `Secret.RedactedData` as `BlockRedacted` (Req 6.1–6.5).
- `Text` and `ToolCalls` are filled exactly as today, so non-replaying adapters and the no-thinking path send the bytes they send today.
- The existing early return when there is no text and no tool call stays first, so a message with only reasoning is dropped whole (Req 6.8).
- `toProviderMessagesImages` and `ModelMessages` gain the current `providerID, modelID`, which `BuildRequest` takes from `splitModel(in.Model)`.

`anthropic.buildBody`: after merging options, `thinkingOn := body["thinking"]` has `type` `enabled` or `adaptive`. For an assistant message:

- If `thinkingOn` and `m.Blocks` contains a `BlockThinking` or `BlockRedacted`, the content is `m.Blocks` in order: `{"type":"thinking","thinking":Text,"signature":Signature}`, `{"type":"redacted_thinking","data":Data}`, `{"type":"text","text":...}`, `{"type":"tool_use",...}` (Req 6.3).
- Otherwise the content is built as today from `Text` and `ToolCalls`, with no thinking blocks (Req 6.4, 6.6).
- The cache mark for a message goes on its last block that is not `thinking` or `redacted_thinking`. Thinking blocks cannot carry `cache_control`.

`bedrock.buildInput` mirrors this with `types.ContentBlockMemberReasoningContent{Value: &types.ReasoningContentBlockMemberReasoningText{Value: types.ReasoningTextBlock{Text, Signature}}}` and `&types.ReasoningContentBlockMemberRedactedContent{Value: decodedBytes}`, only for Anthropic models with thinking on. A `Data` value that does not decode as base64 is left out.

`openai`, `openaicompat`, `google` ignore `Blocks` (Req 6.7).

### Go: `internal/core/agent`

**`runner.go`**

```go
type PromptInput struct {
	// ... existing ...
	// Reasoning is the effort recorded for this prompt. "" means "use the
	// effort recorded on the originating user message" (resume, recover,
	// compact) or, when none is recorded, medium for a capable model.
	Reasoning provider.Effort
}

type ResolvedModel struct {
	// ... existing ...
	Reasoning bool // Capabilities.Reasoning of the step's model
}
```

**`model.go`**

```go
// ReasoningResolver is an optional ModelResolver extension; a resolver
// without it counts every model as not reasoning capable.
type ReasoningResolver interface {
	SupportsReasoning(providerID, modelID string) bool
}
```

`TurnResolve` fills `ResolvedModel.Reasoning` through it. `modelpick.Resolver` implements it with `lookup(...).Capabilities.Reasoning`.

**`reasoning.go` (new)**

```go
// StepEffort is the effort sent on one step (Req 2.5, 2.8, 3.1, 3.2, 4.4, D6).
//	capable false            -> ""
//	off (fallback ran) true  -> ""
//	wrapUp true              -> ""
//	recorded ""              -> medium
//	otherwise                -> recorded (off included)
func StepEffort(recorded provider.Effort, capable, off, wrapUp bool) provider.Effort

// RecordEffort is the value stored on a user message (Req 2.5, 2.6).
//	!capable -> ""; requested "" -> medium; else requested.
func RecordEffort(requested provider.Effort, capable bool) provider.Effort

// SubagentEffort (Req 2.9, 2.10): same provider and model -> parent (off
// included); otherwise RecordEffort("", childCapable).
func SubagentEffort(parent provider.Effort, parentModel, childModel string, childCapable bool) provider.Effort

// recordedEffort returns the reasoning_effort of the newest non-synthetic
// user message in history, or "".
func recordedEffort(history []session.MessageWithParts) provider.Effort

// fallbackApplies (Req 4.1, 4.2): kind invalid_request, ReasoningSent, no
// output in the attempt, and the turn has not fallen back yet.
func fallbackApplies(err error, output, already bool) bool

// noticeText (Req 4.3): "Reasoning was turned off for this turn: " + the
// first 500 characters (runes) of the provider message.
func noticeText(providerMsg string) string
```

**`turn.go`**

- `turn` gets `reasoningOff bool`.
- `run`: before the loop, if `t.in.Reasoning == ""`, set it from `recordedEffort` of the stored history (resume, recover, continue; Req 2.7). Inside `step`, `req.Reasoning = StepEffort(t.in.Reasoning, t.in.reasoningCapable, t.reasoningOff, wrapUp)`. `t.in.reasoningCapable` is set from `ResolvedModel.Reasoning` at each `Resolve()`.
- Fallback: in the retry loop of `run`, after `res = t.step(...)`, when `res.outcome == failed && fallbackApplies(res.err, res.output, t.reasoningOff)`: set `t.reasoningOff = true`, upsert one `notice` part `{"kind": "reasoning_off", "text": noticeText(pe.Message)}` on the failed attempt's message `res.msgID`, and `continue` the inner loop. The retry does not use the step's `RetryPolicy` budget. `step` gets a `rejected` result flag so the failed attempt's message is completed with outcome `completed`, no error and no finish part. The timeline then shows only the notice for it, and `appendAssistant` drops the empty message. If the redo fails, the existing paths handle it (Req 4.5).
- `streamWriter` gets two methods:

```go
// reasoningEnd stores sig on the open reasoning part, sets its time_end and
// closes it, so the next ReasoningDelta opens a new part (Req 5.3, 5.8, 5.9).
func (w *streamWriter) reasoningEnd(sig string)

// redacted stores one redacted Reasoning_Part: data {"text":"",
// "redacted":true,"time_start":now,"time_end":now}, secret
// {"redacted_data": data}. It closes the open part first (Req 5.5, 5.8).
func (w *streamWriter) redacted(data string)
```

- `liveText` gets `signature string`. `commitLocked` passes `Secret: &session.PartSecret{Signature: p.signature}` when set. The existing `close()` already sets `time_end` on step end, error and abort (Req 4.7). A unit test pins that this also holds for a turn aborted during reasoning.
- The `step` type switch handles `provider.ReasoningEnd` and `provider.RedactedReasoning`. Both set `output = true` only when they carry data.
- `runTool` sets `scope.Model = t.in.Model` and `scope.Reasoning = StepEffort(...)` of the current step on the `CallScope`.

**`tools.go`**: `CallScope` gets `Model string` and `Reasoning provider.Effort`.

**`subagent.go`**: when it builds `pin` (line 260) the host reads `ScopeFrom(ctx)`, works out the child's model (the stored `child.Model`, else `s.Models.Turn(nil, ag.Model)`), and sets `pin.Reasoning = SubagentEffort(scope.Reasoning, scope.Model, childModel, capable)`. `ResumeBackground` (line 459) leaves `Reasoning` empty, so the child reuses its own recorded effort.

**`inbox.go` and `claim.go`**: `Submit` stores `in.Reasoning` on the Inbox item. `userMessage` copies `it.ReasoningEffort` to the user message. `beginLocked` sets `in.Reasoning` from `items[0].ReasoningEffort` when the item has no in-memory input. `Recover` and `Resume` leave `in.Reasoning` empty.

### Go: `internal/core/httpapi`

- `PromptRequest`, `CommandRunRequest` and `SkillActivateRequest` get

```go
ReasoningEffort *string `json:"reasoning_effort,omitempty" jsonschema:"Reasoning effort for this prompt: off, low, medium or high. Omitted: medium for reasoning models"`
```

A pointer tells an omitted field from `""`.

- New helper in `prompt_refs.go`:

```go
// promptEffort validates and resolves the effort of a prompt (Req 2.3–2.5).
// A present value that is not exactly off/low/medium/high answers 400 via
// invalid("body.reasoning_effort", "must be one of off, low, medium, high")
// before anything is stored.
func (c *Core) promptEffort(sess session.Session, ag agent.Agent, raw *string) (provider.Effort, error)
```

It resolves the model the turn would use (`c.resolver().Turn(sess.Model, ag.Model)` after any model switch) and applies `agent.RecordEffort`. `submitPrompt` calls it right after the text check, before skills, files or the model switch are touched. A model switch in the same request is applied to a copy of the session for the capability check, and the store write stays where it is.

- `schedule.go` `submit` (scheduled prompts and `Notify`) sets `in.Reasoning` from `Store.LatestReasoningEffort(ctx, id)`.
- `session.go` resume and compact, and `recover.go`, leave `Reasoning` empty (runner resolution).
- `Notify(ctx, id, text string, notice session.Notice)` stores `notice` metadata on the Inbox item; `SubagentHost.Notify` passes `{Source: "subagent", State: outcome, SessionID: childID}`.
- Client types are regenerated with `go -C .. run ./tools/clientgen` (`pnpm run clientgen` in `web/`). `clientgen:check` runs in CI.

### Go: `internal/core/session`

- `Store.LatestReasoningEffort(ctx, sessionID) (string, error)`: `SELECT reasoning_effort FROM message WHERE session_id=? AND role='user' AND synthetic=0 AND reasoning_effort IS NOT NULL ORDER BY seq DESC LIMIT 1`.
- `UpsertPart` validates the new `PartNotice` type, writes `secret`, and keeps a stored secret when an update passes `Secret == nil`. A coalesced commit before the signature arrives therefore never clears it.
- The fork copy (`store.go:454`) copies `secret`. `migrate/data.go` leaves it NULL.

### TypeScript: composer (Req 1, 2.1, 2.2)

**`composer/logic/picks.ts`** (Composer_Picks_Store)

```ts
export const EFFORTS = ["off", "low", "medium", "high"] as const;
export type Effort = (typeof EFFORTS)[number];
export const DEFAULT_EFFORT: Effort = "medium";
/** `bellu.composer.effort.<provider_id>/<model_id>` */
export const effortKey = (modelKey: string) => `bellu.composer.effort.${modelKey}`;
/** Exact lowercase match, else "medium" (Req 1.6). */
export function parseEffort(raw: string | null | undefined): Effort;
/** Saved effort or "medium"; never writes (Req 1.5). */
export function loadEffort(modelKey: string, store?: PickStore): Effort;
/** Writes one key; on failure keeps it in the in-memory map (Req 1.3, 1.8). */
export function saveEffort(modelKey: string, effort: Effort, store?: PickStore): void;
```

These reuse the existing `read`/`write` helpers, which already fall back to the in-memory `memory` map.

**`composer/options.tsx`** `createComposerOptions` adds:

```ts
/** The model in effect: the picked entry, or the Default_Model's entry when the pick is "". */
const selected: () => ModelEntry | undefined;           // createMemo over model(), groups(), fallback()
const reasoningCapable = () => selected()?.reasoning === true;
const [effortRev, bump] = createSignal(0);
/** Derived in the same render as a model change (Req 1.4, 1.7): no effect, no async step. */
const effort = createMemo<Effort>(() => (effortRev(), selected() ? loadEffort(modelKey(selected()!)) : DEFAULT_EFFORT));
const setEffort = (e: Effort) => { const m = selected(); if (m) { saveEffort(modelKey(m), e); bump((n) => n + 1); } };
```

The return value adds `reasoningCapable`, `effort` and `setEffort`. A new `EffortPicker` component (same `CHIP`/`DropdownMenu` style as `AgentPicker`) lists exactly the four options with the current one checked, and the Composer renders it inside `<Show when={options.reasoningCapable()}>` (Req 1.1, 1.2). The read is synchronous from localStorage, so the restored effort is in place before the first submit can run (Req 1.7).

**`session/composer.tsx`** `submit`: the `session.prompt` and `session.command` bodies (and `session.skill`) add `...(options.reasoningCapable() ? { reasoning_effort: options.effort() } : {})` (Req 2.1, 2.2).

### TypeScript: Timeline_Settings_Store (Req 8, 9, 11, 14.2–14.3)

**`session/logic/timeline-settings.ts`** (replaces `timeline-prefs.ts`; the old file is deleted and its imports in `timeline.tsx`, `thought-block.tsx` and `appearance.tsx` move here).

```ts
export const SETTINGS_KEY = "bellu.timeline.v1";
export const LEGACY_THINKING_KEY = "bellu.timeline.thinking";
export const CATEGORIES = ["shell", "edit", "thinking", "subagents", "notices", "tools", "commentary"] as const;
export const DETAIL_CATEGORIES = ["shell", "edit", "thinking"] as const;
export type Category = (typeof CATEGORIES)[number];
export type DetailCategory = (typeof DETAIL_CATEGORIES)[number];
export type Placement = "separate" | "grouped" | "hidden";
export type Details = "expanded" | "collapsed";
export type TimelineDetail = {
  [C in DetailCategory]: { placement: Placement; details: Details };
} & { [C in Exclude<Category, DetailCategory>]: { placement: Placement } };
export type BackgroundActivity = "off" | "left" | "center" | "right";
export type TimelineWidth = "focused" | "comfortable" | "wide";
export interface TimelineSettings {
  detail: TimelineDetail;
  showTurnDiffs: boolean;
  backgroundActivity: BackgroundActivity;
  timelineWidth: TimelineWidth;
}
export type PresetId = "everything" | "detailed" | "compact" | "quiet" | "messages";
export const PRESETS: readonly { id: PresetId; label: string; value: TimelineDetail }[]; // Req 9.2–9.6, in order
export const DEFAULT_SETTINGS: TimelineSettings; // compact, false, "left", "comfortable" (Req 8.2)

// Pure functions
export function parseSettings(raw: string | null): TimelineSettings;        // total, field-level fallback (8.3, 8.4, 8.10)
export function serializeSettings(s: TimelineSettings): string;            // JSON.stringify of the canonical shape
export function applyPreset(s: TimelineSettings, p: PresetId): TimelineSettings; // 9.7
export function detectPreset(d: TimelineDetail): PresetId | "custom";      // 9.8, 9.9
export function setPlacement(s: TimelineSettings, c: Category, p: Placement): TimelineSettings; // 10.4
export function setDetails(s: TimelineSettings, c: DetailCategory, d: Details): TimelineSettings; // 10.4
export function fromLegacy(legacy: string | null): TimelineSettings;       // 11.1–11.4
/** First-read decision: what to use and whether a migration write is due (11.5–11.7). */
export function initialRead(v1: string | null, legacy: string | null): { settings: TimelineSettings; migrate: boolean };

// Reactive store (one createRoot signal, like timeline-prefs.ts today)
export const timelineSettings: () => TimelineSettings;
export function updateTimelineSettings(change: (s: TimelineSettings) => TimelineSettings): void;
```

Store behaviour:

- On module load it reads both keys inside `try`. `initialRead(v1, legacy)` returns `migrate: true` only when `v1 === null`. It then writes `SETTINGS_KEY` and, only if that write did not throw, removes `LEGACY_THINKING_KEY` (Req 11.5, 11.6).
- `updateTimelineSettings` sets the signal first (so every reader in the tab updates synchronously, Req 8.6), then tries `setItem`. A throw is swallowed and the in-memory value stays (Req 8.5).
- A `window` `storage` listener handles events whose `key` is `SETTINGS_KEY` or `null` (a `clear()`). It applies `parseSettings(e.newValue)`, where `null` gives defaults (Req 8.7, 8.8). Storage events are delivered right after the other tab's write, which is well inside 1 second.
- A `createEffect` in the store's root sets `document.documentElement.dataset.timelineWidth` (Req 14.3). `entry.tsx` imports the module before `render(...)` and sets the attribute synchronously, so it is in place before the first Timeline render (Req 14.2).
- Nothing writes `LEGACY_THINKING_KEY` (Req 11.8).

`detectPreset` uses the old app's rule (`bellucode/packages/session-ui/src/timeline/detail.ts` `timelinePreset`): for each category the Placement must match, and Details must match only when the Placement is not `hidden`.

### TypeScript: Row_Builder (Req 10.5–10.13, 10.15, 10.16, 5.7, 11.9)

**`session/logic/rows.ts`**

```ts
export type Row =
  | { kind: "text"; part: Part }
  | { kind: "thought"; part: Part }
  | { kind: "tool"; part: Part }
  | { kind: "group"; parts: Part[] }            // was "tool-group"; may now hold reasoning, notice and compaction parts
  | { kind: "attachment"; part: Part }
  | { kind: "notice"; part: Part }
  | { kind: "compaction" | "finish"; part: Part };

/** Live state the builder needs to force parts visible (Req 10.11). */
export interface RowContext { openCallIds: ReadonlySet<string> }

/** Category of a part, or undefined for parts no Placement controls (Req 10.5–10.7). */
export function categoryOf(part: Part, next: readonly Part[]): Category | undefined;
/** Whether a part must show as its own row whatever its Placement (Req 10.6, 10.7, 10.11, 10.13). */
export function forcedVisible(part: Part, ctx: RowContext): boolean;
/** Rows of one assistant turn (Req 10.8–10.10, 10.15, 10.16). */
export function toRows(parts: readonly Part[], detail: TimelineDetail, ctx?: RowContext): Row[];
export function turnRows(messages: readonly Message[], parts: Readonly<Record<string, readonly Part[]>>, detail: TimelineDetail, ctx?: RowContext): Row[];

/** Placement of a synthetic user message (notice) (Req 10.12, 10.13). */
export function noticePlacement(message: Message, detail: TimelineDetail): "separate" | "hidden";
```

Classification (`categoryOf`):

| Part | Category |
|---|---|
| `reasoning` (redacted included) | `thinking` |
| `tool` named `shell`, `execute`, `bash` | `shell` |
| `tool` named `edit`, `write`, `patch`, `apply_patch` | `edit` |
| `tool` named `subagent`, `task` | `subagents` |
| `compaction`, `notice` | `notices` |
| any other `tool` (MCP and unknown names included) | `tools` |
| `text` followed by a `tool` part later in the same assistant message | `commentary` |
| any other `text`, `attachment`, `finish` | none: always its own row |

`forcedVisible` is true for: parts with no category, tool parts with `status === "error"` or `status === "awaiting_permission"` or whose `call_id` is in `ctx.openCallIds` (built in `timeline.tsx` from `store.state.permissions` and the open questions), notice parts with `data.level === "error"`, and compaction parts whose `data.status` is not `completed`.

Algorithm of `toRows`:

1. For each part compute `category` and `placement` (`detail[category].placement`, or `separate` for parts with no category).
2. Drop parts with `placement === "hidden"` unless `forcedVisible`. Forced parts get `placement = "separate"`.
3. Walk the kept parts in input order. A part with placement `grouped` goes into the current run. Any other kept part ends the run and emits its own row. Hidden parts were removed in step 2, so they do not end a run.
4. On flush, a run of one emits that part's own row; a run of two or more emits `{kind: "group", parts}`.

Callers pass one turn's parts, so a run never spans turns. `turnRows` keeps joining the parts of all messages of a turn first, as today, so a group can span steps of the same turn.

`noticePlacement` reads `message.notice`. With `source === "subagent"` it uses `detail.subagents.placement`; otherwise `detail.notices.placement`. A notice whose `state` is `failed` or `error` is always `separate`. For a subagent or shell source with a non-hidden Placement it returns `separate`. Synthetic messages are their own turns, so `grouped` renders as `separate` (a run of one).

`GROUPABLE` and `STANDALONE` in `rows.ts` are removed; the Timeline_Detail now decides grouping. In `timeline.tsx`, the `tool-group` checks (the row owner lookup in `MessageArticle` and `PartRows`) move to `group`, and the `thinkingDisplay() !== "hidden"` guard on the reasoning `Match` (line 97) is dropped because hidden parts no longer reach the rows. `timeline.tsx` passes `timelineSettings().detail` and a `RowContext` to `turnRows`, and applies `noticePlacement` to synthetic messages in `MessageArticle`.

**`session/tools/tool-group.tsx`** renders a mixed run. The summary line counts tools through the existing `summarize` and adds "thought" and notice counts. Children render through the same `PartRow` the Timeline uses, keyed by part id, so error cards and open state survive updates.

**`session/tools/thought-block.tsx`**

- The initial open state is `expansion.get(part.id) ?? (timelineSettings().detail.thinking.details === "expanded")`, read once on mount. No effect follows later settings changes; user toggles are written to `expansion` (Req 10.14, 11.9).
- With `data.redacted === true` the label is "Redacted thinking", the body is not rendered, and no spinner shows (Req 5.7).
- The elapsed label uses `elapsedLabel(start, end)`: `"<1s"` when `end - start < 1000`, else `` `${Math.floor((end - start) / 1000)}s` `` (Req 7.6). A part with `time_start` and no `time_end` shows "Thinking…" and the spinner, with no time (Req 7.5).

**Expansion memory**: `session/logic/expansion.ts` exports `createExpansionMemory(): { get(id): boolean | undefined; set(id, open): void }`. `timeline.tsx` creates one per mounted session view and provides it through context, so a user's open or closed choice survives the render window unmounting and remounting a row (Req 10.14). The shell and edit renderers (`shell-renderer.tsx`, `edit-renderer.tsx`, `diff-card.tsx` via `collapsible.tsx`) take their initial state from `detail.shell.details` and `detail.edit.details` the same way.

### TypeScript: changed files, background activity, width (Req 12, 13, 14)

**`session/changed-files-row.tsx`** (new)

```ts
export function ChangedFilesRow(props: { sessionId: string; userMessageId: string }): JSX.Element;
```

- It loads `client.session.diff(sessionId, { message_id: userMessageId, patch: true })` once on mount and again on `session.diff` events for a message of the turn.
- It renders nothing when `mode === "disabled"` or `files.length === 0` (Req 12.4).
- It lists every file in response order with path, status, additions and deletions (Req 12.3).
- Selecting a file shows that file's `patch` in the existing `DiffView`, or "Binary file" when `binary`, or "No text changes" when `patch` is empty (Req 12.6).
- A failed load shows the error text and a Retry button inside the row only (Req 12.7).

`timeline.tsx` renders it after the last article of an assistant turn when `timelineSettings().showTurnDiffs` is true and every message of the turn has `time_completed` and the turn is not the running one (Req 12.2, 12.5). The user message id is the user turn that precedes the assistant turn in `turnsOf`.

**Background activity**: `StatusStrip` takes `align: BackgroundActivity` from `timelineSettings().backgroundActivity`. With `off` it does not render `BackgroundIndicator` but keeps the todo pill, `data-subagent-bar` and `data-activity-chip` (Req 13.4). Otherwise it wraps the indicator in a full-width row with `justify-start`, `justify-center` or `justify-end` (Req 13.2). The indicator already counts running items, links each child session, and drops a child on `subagent.background.ended` within the event's render (Req 13.3, 13.6). The new backend has no background shell tool today, so the chips count background subagents. A future background shell list plugs into the same component.

**Width token**: `styles/app.css` adds

```css
:root { --container-session: 688px; }
:root[data-timeline-width="focused"] { --container-session: 560px; }
:root[data-timeline-width="wide"] { --container-session: 960px; }
```

`screen.tsx` replaces both `max-w-[688px]` (Timeline `contentClass` and the Composer column) with `max-w-(--container-session)`. The existing `w-full px-6` keep both columns filling narrow panes with their padding and no horizontal scroll (Req 14.4–14.6). 560px gives about 70 characters per line at 13px after the 24px side padding. 960px matches common wide layouts and stays below the old app's 1000px.

### TypeScript: Settings_Page (Req 9.1, 9.10, 10.1–10.3, 12.1, 13.1, 14.1)

`settings/appearance.tsx` replaces the Thinking section with a "Timeline" section:

- A preset `Segmented` control with Everything, Detailed, Compact, Quiet, Messages in that order. When `detectPreset` returns `custom`, none is selected and a muted "Custom" label shows next to it. "Custom" is not a button (Req 9.1, 9.9, 9.10).
- A table with one row per category: a Placement `Segmented` (Separate, Grouped, Hidden), plus a Details `Segmented` (Expanded, Collapsed) for shell, edit and thinking only. Details is `disabled` while the Placement is `hidden` (Req 10.1–10.3).
- A "Changed files per turn" `Switch` bound to `showTurnDiffs` (Req 12.1).
- A "Background activity" `Segmented` (Off, Left, Center, Right) (Req 13.1).
- A "Timeline width" `Segmented` (Focused, Comfortable, Wide) (Req 14.1).

Every control calls `updateTimelineSettings` with `applyPreset`, `setPlacement`, `setDetails` or a single-field spread.

## Data Models

### SQLite migration `internal/core/session/migrations/0020_reasoning_timeline.sql`

```sql
ALTER TABLE message ADD COLUMN reasoning_effort TEXT;   -- off|low|medium|high, NULL: none (user messages only)
ALTER TABLE message ADD COLUMN notice TEXT;             -- JSON session.Notice, synthetic user messages only
ALTER TABLE part ADD COLUMN secret TEXT;                -- JSON session.PartSecret, reasoning parts only
ALTER TABLE session_inbox ADD COLUMN reasoning_effort TEXT;
ALTER TABLE session_inbox ADD COLUMN notice TEXT;
```

`messageCols`, `scanMessage`, `insertMessage`, `partCols`, `scanPart`, `insertPart`, `inboxCols` and `scanInbox` gain the new columns.

### Go types (`session/types.go`, `session/inbox.go`)

```go
const PartNotice = "notice"

type Message struct {
	// ... existing ...
	// ReasoningEffort is the effort of a user message; "" for none.
	ReasoningEffort string  `json:"reasoning_effort,omitempty"`
	// Notice describes a synthetic user message the runtime wrote.
	Notice *Notice `json:"notice,omitempty"`
}

type Notice struct {
	Source    string `json:"source"`               // "subagent", "shell"
	State     string `json:"state,omitempty"`      // completed, aborted, failed
	SessionID string `json:"session_id,omitempty"` // the child session for a subagent
}

type Part struct {
	// ... existing ...
	// Secret holds provider data that must be replayed but never shown:
	// never published in events and never returned by the API.
	Secret *PartSecret `json:"-"`
}

type PartSecret struct {
	Signature    string `json:"signature,omitempty"`
	RedactedData string `json:"redacted_data,omitempty"`
}

type InboxItem struct {
	// ... existing ...
	ReasoningEffort string  `json:"reasoning_effort,omitempty"`
	Notice          *Notice `json:"notice,omitempty"`
}
```

### Part data shapes (`part.data`, visible to clients)

| Part | `data` | `secret` |
|---|---|---|
| reasoning, streamed | `{"text": "...", "time_start": 1717000000000, "time_end": 1717000004200}` (`time_end` absent while open) | `{"signature": "EqQBCkgI..."}` or NULL |
| reasoning, redacted | `{"text": "", "redacted": true, "time_start": T, "time_end": T}` | `{"redacted_data": "EmwKAhgB..."}` |
| notice | `{"kind": "reasoning_off", "level": "info", "text": "Reasoning was turned off for this turn: <first 500 chars>"}` | NULL |

The JSON encoding of `secret` keeps every valid UTF-8 string byte for byte. Signatures and redacted data are base64 ASCII, and thinking text arrives as JSON-decoded UTF-8, so the round trip is exact (Req 5.6).

### API request field

```jsonc
// POST /api/session/{id}/prompt (and /command, /skill)
{
  "text": "refactor the parser",
  "model": { "provider_id": "anthropic", "model_id": "claude-sonnet-4-5" },
  "reasoning_effort": "high"   // optional; "off" | "low" | "medium" | "high"
}
// 400 for {"reasoning_effort": "HIGH"} or {"reasoning_effort": ""}:
// {"message": "body.reasoning_effort: must be one of off, low, medium, high", "fields": [...]}
```

### localStorage

| Key | Value |
|---|---|
| `bellu.composer.effort.<provider_id>/<model_id>` | `off` \| `low` \| `medium` \| `high` |
| `bellu.timeline.v1` | JSON Timeline_Settings, shape below |
| `bellu.timeline.thinking` | legacy; read once for migration, then removed |

```json
{
  "detail": {
    "shell":      { "placement": "grouped",  "details": "collapsed" },
    "edit":       { "placement": "grouped",  "details": "collapsed" },
    "thinking":   { "placement": "grouped",  "details": "collapsed" },
    "subagents":  { "placement": "separate" },
    "notices":    { "placement": "grouped" },
    "tools":      { "placement": "grouped" },
    "commentary": { "placement": "separate" }
  },
  "showTurnDiffs": false,
  "backgroundActivity": "left",
  "timelineWidth": "comfortable"
}
```

This is the default value (the `compact` preset). The legacy migration maps `expanded` to thinking `separate`/`expanded`, `collapsed` to `separate`/`collapsed`, and `hidden` to `hidden`/`collapsed`. Any other legacy value gives the defaults.

### Presets (Req 9.2–9.6)

| Preset | shell | edit | thinking | subagents | notices | tools | commentary |
|---|---|---|---|---|---|---|---|
| everything | separate/expanded | separate/expanded | separate/expanded | separate | separate | separate | separate |
| detailed | separate/expanded | separate/expanded | grouped/collapsed | separate | grouped | grouped | separate |
| compact | grouped/collapsed | grouped/collapsed | grouped/collapsed | separate | grouped | grouped | separate |
| quiet | hidden/collapsed | grouped/collapsed | hidden/collapsed | separate | hidden | hidden | separate |
| messages | hidden/collapsed | hidden/collapsed | hidden/collapsed | hidden | hidden | hidden | separate |

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system-essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

Overlapping criteria were merged during reflection. The effort tables of Req 2.5, 2.8, 2.9 and 2.10 are one property. The Req 3 mapping criteria are one property, and the non-capable identity check (3.1) is combined with the merge check (3.10). Capture, storage and publication of reasoning parts (5.3, 5.5, 5.8, 5.9, 7.1, 7.2) are one agent-level property. Visibility (10.6, 10.7, 10.10, 10.11, 10.13, 10.15) is one property, and grouping and order (10.8, 10.9, 10.16) are another. The notice truncation of 4.3 is part of the fallback property. Criteria classified as examples, smoke or integration checks are listed under Testing Strategy.

**Backend (Go, `pgregory.net/rapid`)**

### Property 1: Effort parsing accepts exactly four values

*For any* string `s`, `provider.ParseEffort(s)` returns `ok == true` if and only if `s` is exactly one of `off`, `low`, `medium`, `high`, and then returns `s` itself. When `ok == false` (the empty string and case variants included), `submitPrompt` answers 400 and the store holds no new message or Inbox item.

**Validates: Requirements 2.4**

### Property 2: Effort resolution tables

*For any* requested effort in {`""`, `off`, `low`, `medium`, `high`} and any booleans `capable`, `off`, `wrapUp`: `RecordEffort(e, false) == ""`; `RecordEffort("", true) == medium`; `RecordEffort(e, true) == e` for `e != ""`; `StepEffort` returns `""` whenever `capable` is false, `off` is true or `wrapUp` is true, else `medium` for a recorded `""` and the recorded value otherwise. *For any* parent effort and model strings, `SubagentEffort` returns the parent effort (including `off`) when parent and child models are equal, and `RecordEffort("", childCapable)` otherwise.

**Validates: Requirements 2.5, 2.8, 2.9, 2.10, 3.1, 4.4**

### Property 3: Recorded effort comes from the newest real user message

*For any* generated history of user, synthetic user and assistant messages with random `reasoning_effort` values, `recordedEffort(history)` equals the `reasoning_effort` of the last user message with `synthetic == false`, or `""` when there is none. The value equals what `Store.LatestReasoningEffort` returns for the same messages written to a store.

**Validates: Requirements 2.7**

### Property 4: Per-provider reasoning mapping

*For any* effort, `maxTokens` in [1, 200000], `maxOut` in [0, 200000] and Bedrock model id drawn from Anthropic and non-Anthropic patterns:
- every family function returns `nil` for `""` and `off`;
- `Anthropic(e, m)` is `nil` when `m <= 1024`, else `thinking.type == "enabled"` and `budget_tokens == max(1024, min(AnthropicBudget[e], m-1))`;
- `Bedrock(model, e, m)` equals `Anthropic(e, m)` for Anthropic ids and is `nil` otherwise;
- `OpenAIResponses(e) == {reasoning: {effort: e, summary: "auto"}}`;
- `Compat(e) == {reasoning_effort: e}`;
- `Google(e, o)` has `includeThoughts == true` and the `fitThinking` budget of `GoogleBudget[e]`;
- the unclamped budgets and effort ranks strictly increase from `low` to `medium` to `high`.

**Validates: Requirements 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9, 3.11**

### Property 5: Reasoning touches only reasoning keys

*For any* generated `provider.Request` (random messages, tools, `MaxOut`, `Options`, `cfg.Options` including same-named reasoning keys) and each adapter (`anthropic`, `openai`, `openaicompat`, `google`, `bedrock`): the body built with `Reasoning == ""` equals the body built from the same request with `Blocks` cleared (so the new fields never change a non-reasoning request) and holds no reasoning key that is absent from `cfg.Options` and `req.Options`. A golden-body unit test per adapter, recorded before the change, pins that this body is the pre-feature body. The body built with an active effort differs from it only in that family's reasoning keys, whose values equal the Reasoning_Mapper output. *For any* maps `body` and `opts`, `Merge(body, opts)` yields `body` with exactly the keys of `opts` overwritten.

**Validates: Requirements 3.1, 3.10**

### Property 6: Reasoning data round trip in the store

*For any* session with messages carrying random `reasoning_effort` and `notice` values and reasoning parts with arbitrary UTF-8 text, signature and redacted data (empty, long and non-ASCII strings included), writing them, closing and reopening the database, then calling `Messages` returns equal values field by field, `Secret` included. An update of a part with `Secret == nil` keeps the stored secret.

**Validates: Requirements 2.6, 5.6**

### Property 7: Anthropic and Bedrock streams capture signatures and redacted blocks

*For any* generated Anthropic SSE stream of interleaved `text`, `thinking` (with zero or more `thinking_delta` and `signature_delta` chunks, sometimes missing `content_block_stop`), `redacted_thinking` and `tool_use` blocks, with random malformed reasoning events inserted: the parsed parts contain one `ReasoningEnd` per stopped `thinking` block whose `Signature` equals the in-order concatenation of that block's signature chunks; each `ReasoningEnd` comes after the block's last `ReasoningDelta` and before any part of a later block; each non-empty `redacted_thinking` block yields one `RedactedReasoning` in block order; and the parts equal those parsed from the same stream with the malformed events removed. The same holds for generated Bedrock Converse streams with reasoning text, signature and redacted content deltas.

**Validates: Requirements 4.6, 5.1, 5.2, 5.4**

### Property 8: One stored Reasoning_Part per thinking block

*For any* generated sequence of provider parts (`ReasoningDelta`, `ReasoningEnd`, `RedactedReasoning`, `TextDelta`, `ToolCall`, ending in `Finish`, an error or an abort) streamed by the fake provider through a step:
- the number of stored reasoning parts equals the number of thinking blocks plus redacted blocks, and back-to-back blocks are never merged;
- each streamed part's text equals the concatenation of its deltas, and its `Secret.Signature` equals the `ReasoningEnd` signature (absent when the block had none or never ended);
- redacted parts have `text == ""`, `redacted == true`, `Secret.RedactedData` equal to the data, and `time_start == time_end`;
- every reasoning part has `time_end >= time_start` after the step;
- one `reasoning.delta` event is published per non-empty delta, in order, with the part's id, and the part's first `message.part.updated` comes before its first `reasoning.delta`.

**Validates: Requirements 4.7, 5.3, 5.5, 5.8, 5.9, 7.1, 7.2**

### Property 9: Secrets never leave the backend

*For any* reasoning parts with random non-empty signatures and redacted data, no event captured on the bus (`message.part.updated`, `reasoning.delta`, `message.updated`) and no JSON response of the session message routes contains the signature or the redacted data as a substring.

**Validates: Requirements 5.10**

### Property 10: Signed thinking replay preserves blocks

*For any* generated history of assistant messages from the current provider and model, each with a random ordered mix of text, tool, signed reasoning, unsigned reasoning and redacted parts (reasoning-only messages included), and a request with thinking on: the Anthropic body's assistant content equals, in stored part order, `thinking` blocks for exactly the signed parts (text and signature byte-identical), `redacted_thinking` blocks for exactly the redacted parts (data byte-identical), and the text and `tool_use` blocks. Unsigned reasoning never appears, and messages with no text or tool call are absent. With thinking off (effort `off`, not capable, or `max_tokens <= 1024`), no `thinking` or `redacted_thinking` block appears and the body equals the body built before this feature. The Bedrock input satisfies the same rule with `ReasoningContent` blocks.

**Validates: Requirements 6.1, 6.2, 6.3, 6.4, 6.6, 6.8**

### Property 11: No replay across providers or models

*For any* history that mixes assistant messages from several provider IDs and model IDs: in an Anthropic or Bedrock request, only messages whose provider ID and model ID both equal the request's contribute reasoning blocks, and the other messages keep their text and `tool_use` blocks. In `openai`, `openaicompat` and `google` request bodies, no stored signature or redacted data appears as a substring.

**Validates: Requirements 6.5, 6.7**

### Property 12: Reasoning fallback

*For any* scripted fake provider run (a first attempt that fails with a random error kind, with `ReasoningSent` random, with or without output before the error; a redo that succeeds or fails; a random number of later steps; and a second turn):
- the turn redoes the request without reasoning exactly once if and only if the error is `invalid_request` with `ReasoningSent` and no output;
- exactly one `notice` part exists for that turn, and its text is the prefix plus the first 500 characters of the provider message;
- every later request of the turn has `Reasoning == ""`;
- a failed redo ends the turn as failed with the redo's error and the notice kept;
- in every other case the existing retry path runs with reasoning unchanged;
- the second turn's first request carries the recorded effort.

**Validates: Requirements 4.1, 4.2, 4.3, 4.4, 4.5**

### Property 13: OpenAI reasoning events pass through unchanged

*For any* generated OpenAI Responses stream that mixes `response.reasoning_summary_text.delta`, `response.reasoning_text.delta` and `response.reasoning.delta` events (empty deltas included) with text and tool events, the emitted `ReasoningDelta` texts equal, in order, exactly the non-empty deltas of those events.

**Validates: Requirements 7.7**

**Frontend (TypeScript, `fast-check` with `vitest`)**

### Property 14: Stored effort parsing is total

*For any* string or `null`, `parseEffort` returns one of `off`, `low`, `medium`, `high`; it returns the input when the input is exactly one of them and `medium` otherwise. `loadEffort` for a key with no stored value returns `medium` and performs no write.

**Validates: Requirements 1.5, 1.6**

### Property 15: Saving one model's effort leaves the others alone

*For any* set of `provider/model` keys with random saved efforts, any key `k` and effort `e`, and a store that either works or throws on every write: after `saveEffort(k, e)`, `loadEffort(k) === e` and `loadEffort(j)` is unchanged for every `j !== k`.

**Validates: Requirements 1.3, 1.8**

### Property 16: Timeline settings round trip

*For any* valid `TimelineSettings` value `s`, `parseSettings(serializeSettings(s))` deep-equals `s`.

**Validates: Requirements 8.9**

### Property 17: Total parse with field-level fallback

*For any* string (invalid JSON, JSON non-objects, the empty string included) and *for any* JSON object built from random valid and invalid values for each field (each category's Placement and Details separate, unknown extra fields added): `parseSettings` does not throw and returns a valid `TimelineSettings`. Every valid input field is kept, every missing or invalid field equals its `DEFAULT_SETTINGS` value, and a non-object input yields `DEFAULT_SETTINGS`.

**Validates: Requirements 8.3, 8.4, 8.10**

### Property 18: Preset apply and detect round trip

*For any* `TimelineSettings` `s` and preset `p`, `applyPreset(s, p).detail` deep-equals `PRESETS[p].value`, `detectPreset(applyPreset(s, p).detail) === p`, and `showTurnDiffs`, `backgroundActivity` and `timelineWidth` are unchanged.

**Validates: Requirements 9.7, 9.11**

### Property 19: Preset detection follows the hidden-aware rule

*For any* `TimelineDetail` `d`, `detectPreset(d)` returns the first preset whose Placement equals `d`'s for every category and whose Details equals `d`'s for every category whose Placement in `d` is not `hidden`, and returns `"custom"` when no preset qualifies. Changing the Details of a hidden category never changes the result.

**Validates: Requirements 9.8, 9.9**

### Property 20: Single-field edits are isolated

*For any* `TimelineSettings` `s`, category `c` and Placement `p`, `setPlacement(s, c, p)` differs from `s` only in `detail[c].placement`. *For any* detail category `c` and Details `x`, `setDetails(s, c, x)` differs from `s` only in `detail[c].details`.

**Validates: Requirements 10.4**

### Property 21: Part categories

*For any* part, with tool names drawn from the listed names, MCP-style names (`server_tool`) and random strings, `categoryOf` returns `thinking` for reasoning parts, `shell`, `edit` or `subagents` for exactly the listed tool names, `notices` for compaction and notice parts, `tools` for every other tool, `commentary` for a text part followed by a tool part later in the same message, and no category for other text, attachment and finish parts.

**Validates: Requirements 10.5, 10.6**

### Property 22: Visibility invariant

*For any* generated assistant turn (parts of every type, random tool names and statuses, random open call ids, random compaction and notice states) and *for any* `TimelineDetail`, the set of part ids in the rows of `toRows` equals the input ids minus the parts whose category Placement is `hidden` and that `forcedVisible` does not keep. Every part with no category (final text, attachment, finish), every error or awaiting-permission tool part, every part with an open call id, and every error notice or unfinished compaction appears as its own non-group row.

**Validates: Requirements 10.6, 10.7, 10.10, 10.11, 10.13, 10.15**

### Property 23: Order and grouping invariant

*For any* generated turn and `TimelineDetail`, flattening the rows of `toRows` (group rows expanded in place) gives the shown parts in input order. Every part whose Placement is `separate` or that is forced visible is its own row. Every group row holds two or more parts that are consecutive among the shown parts, and all of them have Placement `grouped`. No two adjacent rows are both groups or a group and a grouped single part.

**Validates: Requirements 10.8, 10.9, 10.16**

### Property 24: Notice placement

*For any* synthetic message with random `notice` metadata (source subagent, shell or absent; state completed, aborted or failed) and *for any* `TimelineDetail`, `noticePlacement` returns `separate` when the state is failed. Otherwise it returns `hidden` exactly when the controlling Placement (`subagents` for subagent notices, `notices` for all others) is `hidden`, and `separate` in all other cases.

**Validates: Requirements 10.12, 10.13**

### Property 25: Legacy migration mapping and precedence

*For any* pair (`v1`, `legacy`) of `string | null`: when `v1 !== null`, `initialRead` returns `parseSettings(v1)` with `migrate === false` whatever `legacy` holds. When `v1 === null`, it returns `migrate === true` and `DEFAULT_SETTINGS` with the thinking detail replaced by `separate/expanded`, `separate/collapsed` or `hidden/collapsed` for `legacy` exactly `expanded`, `collapsed` or `hidden`, and `DEFAULT_SETTINGS` unchanged for every other value, `null` included.

**Validates: Requirements 11.1, 11.2, 11.3, 11.4, 11.7**

### Property 26: Migration is idempotent

*For any* legacy value (absent included) and an in-memory storage, running the store's first-read migration twice leaves the same `bellu.timeline.v1` value and the same settings as running it once, and the legacy key is absent after the first successful run.

**Validates: Requirements 11.10**

### Property 27: Elapsed thinking label

*For any* integers `start <= end`, `elapsedLabel(start, end)` is `"<1s"` when `end - start < 1000`, and otherwise `` `${Math.floor((end - start) / 1000)}s` ``.

**Validates: Requirements 7.6**

### Property 28: Reasoning delta reducer

*For any* split of a reasoning text into delta chunks, interleaved with deltas for unknown part ids and with `message.part.updated` snapshots, applying the events with the reducer in `session/logic/deltas.ts` leaves the thinking row text equal to the concatenation of its chunks, ignores the unknown-id deltas, and after the final `message.part.updated` equals the stored text.

**Validates: Requirements 7.3, 7.4**

### Property 29: Changed-files rows list every file

*For any* list of `FileChange` values, the pure helper `fileRows(files)` that `ChangedFilesRow` renders returns one entry per file in input order, with path, status, additions and deletions equal to the input.

**Validates: Requirements 12.3**

## Error Handling

| Condition | Where | Behaviour |
|---|---|---|
| `reasoning_effort` present and not exactly `off`/`low`/`medium`/`high` (including `""`) | `httpapi.promptEffort` | `invalid("body.reasoning_effort", "must be one of off, low, medium, high")` gives HTTP 400 before anything is stored or any turn starts (Req 2.4). |
| Model of a step is not reasoning capable, or the resolver lacks `ReasoningResolver` | `agent.StepEffort` | `Request.Reasoning = ""`, and the adapter builds the same body as today (Req 3.1). |
| Anthropic or Bedrock Anthropic `max_tokens <= 1024` | `reasoning.Anthropic` | No `thinking` key, `ReasoningSent` stays false, and no thinking blocks are replayed (Req 3.4, 6.6). |
| Provider rejects reasoning: `invalid_request` with `ReasoningSent` and no output | `turn.run` | One redo without reasoning, one `notice` part, reasoning off for the rest of the turn (Req 4.1, 4.3, 4.4). The redo does not use the retry budget. |
| Redo also fails | `turn.run` | Existing `publishError` and failed outcome with the redo's error; the notice stays (Req 4.5). |
| Other error kinds, or an error after output | `turn.step` / `RetryPolicy` | Existing retry and failure paths, with reasoning kept (Req 4.2). |
| Undecodable reasoning event, or a `thinking_delta`/`signature_delta`/`redacted_thinking` without its field | anthropic and bedrock `parse` | Skip the event, `slog.Warn` with the event type, continue the stream (Req 4.6). |
| `signature_delta` for an index with no open thinking block | anthropic `parse` | Skip and warn. |
| Thinking block with no `content_block_stop` (stream dropped or aborted) | anthropic `parse` / `streamWriter.close` | No `ReasoningEnd`, so the part is stored with its text and no signature. `close()` sets `time_end` (Req 4.7, 5.9). |
| Stored redacted data that does not decode as base64 (Bedrock replay) | `bedrock.buildInput` | Leave that block out. A stale or bad block may then be rejected with `invalid_request`, which the fallback handles. |
| Anthropic rejects replayed blocks (for example after a system prompt change) | provider | `invalid_request` with `ReasoningSent`, handled by the fallback. Without thinking, `buildBody` sends no thinking blocks. |
| Storage error while writing a reasoning part or notice | `turn.setStoreErr` | Existing behaviour: the step fails with the storage error. |
| localStorage unavailable or a write throws (effort or timeline settings) | `picks.ts`, `timeline-settings.ts` | Keep the value in memory for the page, show nothing, keep sending the in-memory effort (Req 1.8, 8.5). |
| Migration write fails | `timeline-settings.ts` | Use migrated values in memory and keep the legacy key so the next load migrates again (Req 11.6). |
| Corrupt `bellu.timeline.v1` | `parseSettings` | Field-level defaults, or full defaults for non-objects (Req 8.3, 8.4). The legacy key is ignored while the v1 key exists (Req 11.7). |
| Turn diff load fails | `ChangedFilesRow` | Error text and Retry inside the row; other rows unchanged (Req 12.7). |
| Turn diff reports `mode: "disabled"` or no files | `ChangedFilesRow` | Render nothing (Req 12.4). |

## Testing Strategy

The suite uses both kinds of test. Property tests check the universal rules above over generated inputs. Example tests cover UI wiring, specific values and error cases. Both libraries are already in the repo: `pgregory.net/rapid` (Go, `go.mod`) and `fast-check` with `vitest` (`web/packages/app/package.json`).

### Property test rules

- Each correctness property is implemented by **one** property-based test.
- Each runs at least 100 iterations. Use rapid's default of 100 checks (`-rapid.checks` stays at 100 or more in CI) and `fc.assert(..., { numRuns: 100 })` (or higher).
- Each test starts with a tag comment in the repo's existing style (see `session/roundtrip_property_test.go`):

```go
// Feature: reasoning-timeline-parity, Property 4: Per-provider reasoning mapping
//
// **Validates: Requirements 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9, 3.11**
```

```ts
// Feature: reasoning-timeline-parity, Property 22: Visibility invariant
```

- Generators include the edge cases named in the prework: `null` and empty strings, case variants of effort names, `max_tokens` at 1, 1024, 1025 and the budgets ±1, thinking blocks with no stop or no signature, reasoning-only assistant messages, hidden categories with forced parts, and unknown tool names.

### Property test locations

| Properties | File |
|---|---|
| 1 | `internal/core/provider/effort_property_test.go`, plus an example in `internal/core/httpapi/prompt_effort_test.go` for the no-side-effect 400 |
| 2, 3, 12 | `internal/core/agent/reasoning_property_test.go` (fake provider from `provider/fake`, extended with scripted errors and `ReasoningSent`) |
| 4 | `internal/core/provider/reasoning/reasoning_property_test.go` |
| 5 | `internal/core/provider/{anthropic,openai,openaicompat,google,bedrock}/reasoning_property_test.go`, sharing a request generator from `provider/streamprop` |
| 6 | extend `internal/core/session/roundtrip_property_test.go` generators with `ReasoningEffort`, `Notice`, `Secret` |
| 7 | `internal/core/provider/anthropic/stream_property_test.go` and `bedrock/stream_property_test.go` (extend the existing generators) |
| 8, 9 | `internal/core/agent/reasoning_stream_property_test.go` (captures bus events through `event.Bus`) |
| 10, 11 | `internal/core/agent/replay_property_test.go` (BuildRequest, then the adapter's `buildBody`/`buildInput` in the same package test via an exported test hook) |
| 13 | extend `internal/core/provider/openai/stream_property_test.go` |
| 14, 15 | `web/packages/app/src/composer/logic/picks.property.test.ts` |
| 16–20, 25, 26 | `web/packages/app/src/session/logic/timeline-settings.property.test.ts` |
| 21–24 | `web/packages/app/src/session/logic/rows.property.test.ts` |
| 27 | `web/packages/app/src/session/logic/duration.property.test.ts` |
| 28 | extend `web/packages/app/src/session/logic/deltas.property.test.ts` |
| 29 | `web/packages/app/src/session/changed-files.property.test.ts` |

### Example and unit tests

- **Composer** (`composer/model-picker.test.tsx`, new `composer/effort-picker.test.tsx`, `session/composer.test.tsx`): four options with the current one checked for a capable model (1.1); hidden for a non-capable model (1.2); same-render update on model switch (1.4); restore after re-creating options with seeded storage (1.7); `reasoning_effort` present or absent in prompt, command and skill bodies (2.1, 2.2).
- **httpapi** (`prompt_effort_test.go`): effort reaches the Inbox item and user message (2.3); omitted effort gives `medium` for capable and none for non-capable models (2.5); resume, recover, schedule and notify reuse the recorded effort (2.7).
- **agent**: subagent launch on the same and on a different model (2.9, 2.10) through `SubagentHost` with a fake resolver; `time_end` set on completion, error and abort mid-reasoning (4.7); wrap-up step sends `Reasoning == ""` (D6).
- **Thought block** (`thought-block.test.tsx`): redacted label, no body, no spinner (5.7); in-progress state (7.5); reload from stored parts (7.8); initial state from thinking Details, user toggle kept across a Details change and a remount (10.14, 11.9).
- **Timeline settings store**: only `bellu.timeline.v1` written (8.1); defaults value (8.2); throwing storage (8.5); synchronous same-tab update (8.6); `StorageEvent` with a new value and with `newValue: null` (8.7, 8.8); migration write then legacy removal order and kept legacy on failure (11.5, 11.6); no write to the legacy key across many updates (11.8).
- **Presets**: table test of the five presets against Req 9.2–9.6.
- **Settings page** (`settings/appearance.test.tsx`): preset order and "Custom" as a label only (9.1, 9.10); per-category controls and disabled Details for hidden categories (10.1–10.3); toggle, background and width controls with defaults selected (12.1, 13.1, 14.1); no standalone Thinking control (11.8).
- **Changed files** (`session/changed-files-row.test.tsx`): row after a completed turn and before the next user message (12.2); no row while running, for zero files, or when disabled (12.4); toggle adds and removes rows without reload (12.5); file diff, "Binary file", "No text changes" (12.6); load failure with Retry (12.7).
- **Background activity** (`status-strip.test.tsx`, `background-indicator.test.tsx`): alignment classes per option, `off` keeps the todo pill, subagent bar and activity chip (13.2, 13.4); count and links (13.3); live move on setting change (13.5); removal on `subagent.background.ended` (13.6).
- **Width**: `data-timeline-width` set before the first render and updated on change (14.2, 14.3); smoke test that the Timeline content and the Composer column both use `max-w-(--container-session)` and that `app.css` defines 560px, 688px and 960px (14.4, 14.5). The narrow-pane fill (14.6) is checked manually in the desktop build at 480px and 800px pane widths, because jsdom does no layout.
- **Generated client**: `pnpm run clientgen:check` passes after the Go API change.

### Commands

```bash
go test ./internal/core/...                      # rapid uses 100 checks by default
cd web && pnpm --filter @bellucode/app test      # vitest run (no watch)
cd web && pnpm run clientgen:check
```

## Open questions

These are places where the design goes slightly beyond or narrows the requirements. Each can go back to requirements clarification if you prefer a different answer.

1. **Wrap-up step (D6).** The design sends the step-limit wrap-up step without reasoning, because Anthropic rejects an assistant prefill while thinking is on. Requirements 2 and 3 do not mention this exception.
2. **Bedrock capture (D8).** Requirement 5 names only the Anthropic adapter, but Requirement 6 replays to Bedrock Anthropic. The design captures signatures and redacted content from Bedrock streams too.
3. **Notice metadata (D5).** Requirement 10.12 needs to know a synthetic message's source. The design adds a `notice` column on messages and Inbox items and changes `Notify` to pass it. The new backend has no background shell tool, so only subagent notices exist today.
4. **Steer prompts (D7).** A steer prompt that joins a running turn records its own effort but does not change the running turn's effort.
