# Design Document

## Overview

This design closes the remaining gaps of `docs/opencode-parity.md` in 17 small slices, each mapped to the OpenCode file that is the reference, and adds a live differential harness. Every slice is additive: the agent loop structure, the session store, the HTTP API shape and the reasoning-off fallback stay. Language: Go (`internal/core`, `tools`) and TypeScript (`web/packages/app`, one Bun script in `tools/liveparity/oracle`).

Slices and reference files:

| Req | Slice | Bellu location | OpenCode reference |
|---|---|---|---|
| 1 | Catalog disk cache | `catalog/cache.go`, `catalog.go` | `core/src/models-dev.ts` populate/refresh |
| 2 | Cost tiers | `catalog/modelsdev.go`, `session/cost.go` | `models-dev.ts`, `ai/src/cost.ts` |
| 3, 4 | Prompt layering | `agent/promptlayer.go`, `agent/prompts/family/*.txt`, `build.txt` | `core/src/plugin/optimize.ts`, `plugin/system-prompt/*.txt`, `session/system-prompt.ts` |
| 5 | Empty-response continuation | `agent/turn.go` | `runner/llm.ts` `CONTINUE_AFTER_EMPTY_RESPONSE` |
| 6 | Tool result images | `agent/request.go`, `provider/provider.go`, adapters | `openai-chat.ts` `lowerToolMessages`, `anthropic-messages.ts`, `gemini.ts`, `openai-responses.ts` |
| 7 | Responses routing | `provider/route`, `azure`, `xai`, `copilot` | `ai/src/route`, `providers/azure.ts`, `xai.ts`, `github-copilot.ts` |
| 8 | Effort updates | `provider/anthropic`, `provider/openai`, `variant` | `ai/src/effort-updates.ts`, `anthropic-messages.ts` |
| 9 | Gemini cache tokens | `provider/google/google.go` | `protocols/gemini.ts:477` |
| 10 | Bedrock cache TTL | `provider/bedrock/cache.go` | `protocols/utils/bedrock-cache.ts` |
| 11 | Quota vs rate limit | `provider/errors.go`, `agent/retry.go` | `ai/src/provider-error.ts` |
| 12 | Headers | `provider/*` constructors, `provider/httpheaders.go` | OpenCode provider files (`openrouter.ts`) |
| 13 | Media recovery | `agent/turn.go`, `agent/mediarecover.go` | `runner/step.ts` (`MAX_MEDIA_RECOVERIES`), `runner/llm.ts:46` |
| 14 | Final step | `agent/turn.go` | `runner/llm.ts:48,375` (`MAX_STEPS_PROMPT`) |
| 15 | Idle precompute | `agent/precompute.go`, `runner.go` | `core/src/session/compaction.ts` |
| 16 | Thought topic | `web/.../thought-block.tsx` | OpenCode UI thought block |
| 17 | Live parity | `tools/liveparity` | `cli/src/run`, `packages/http-recorder` |

## Architecture

```mermaid
flowchart LR
  subgraph Prompt
    PL[promptlayer.go] --> PF[promptFor]
  end
  subgraph Loop
    T[turn.go] --> EC[empty streak]
    T --> MR[mediarecover.go]
    T --> FS[final step]
    R[runner.go] --> PC[idle precompute]
  end
  subgraph Providers
    RQ[agent/request.go] -->|Message.ToolImages| AD[adapters]
    RT[route] --> AD
    ER[errors.go classify] --> RY[retry.go]
  end
  subgraph Catalog
    CC[cache.go] --> CA[catalog.go]
    CA --> CP[session/cost.go]
  end
  subgraph Live
    H[liveparity runner] --> OR[oracle.ts via bun]
    H --> BE[bellu serve]
    OR --> PX[recording proxy]
    BE --> PX
    PX --> PRV[real provider]
    PX --> CMP[compare + report]
  end
```

## Components and Interfaces

### Catalog cache (Req 1)
New file `internal/core/catalog/cache.go`.

```go
type diskCache struct{ dir string }                 // dir = <data dir>/catalog
type cached struct {
    Body   []byte
    ETag   string
    Digest string    // sha256 hex of Body
    Saved  time.Time
}
func (d diskCache) Load() (cached, bool)             // false when missing, unreadable or digest mismatch
func (d diskCache) Store(c cached) error             // temp file + rename
func (d diskCache) Touch() error                     // 304: update Saved only
```

`Options` gains `CacheDir string`. `New` parses the cache first and falls back to `Bundled()`. `Refresh` sends `If-None-Match`, handles 200 (parse, then store), 304 (touch, keep), and error (keep current, record). `Fetch` returns the ETag and status through a small result struct; its existing signature stays as a wrapper.

### Cost tiers (Req 2)
`catalog.Cost` gains `Tiers []CostTier{OverTokens int; Input, Output, CacheRead, CacheWrite *float64}`. `modelsdev.go` maps `context_over_200k` to a tier with threshold 200000 and maps `tiers[]` with their own thresholds. `session/cost.go` gets `Price(c Cost, in tokens) Rates`, which picks the highest tier whose threshold is below the request's input tokens (including cache tokens, as in `ai/src/cost.ts`) and falls back per field to the base price. The model JSON gains an optional `tiers` array.

### Prompt layering (Req 3, 4)
New `agent/promptlayer.go`, embedded `agent/prompts/family/*.txt` copied from OpenCode.

```go
type PromptMode int // ModeOverride, ModeAppend, ModeAfterFirstLine
type PromptRule struct {
    Match func(m ModelMatch) (name string, ok bool)
    Mode  PromptMode
}
type ModelMatch struct{ ID, Name, Family string }
func SelectFamilyPrompt(m ModelMatch) (text string, mode PromptMode, ok bool)
func ApplyPrompt(base, family string, mode PromptMode) string
```

Rules run in the order of `optimize.ts` (OpenAI, Anthropic, Arcee, Meta, Kimi); the first rule that matches wins. `promptFor` keeps its first branch (a config prompt is returned unchanged), keeps the `prompts/<agent>.<family>.txt` lookup for agent-specific variants, then applies the Family_Prompt to the agent prompt. Secure Build and the other agents are untouched because they live in the agent prompt, which is only extended or replaced where the OpenCode mode says so. For `override` mode the Secure Build section is re-appended, so the security section is never lost (Req 3.12).

`build.txt` loses the "Narrate as you work" line. The shell guidance line "Do not chain shell commands with separators like `echo "===="` or `printf '---'`..." is added to `toolGuidance` for the `shell` tool, in the same words as `core/src/session/system-prompt.ts:24`, so it appears only when the shell tool is offered.

### Empty response (Req 5)
`turn.go` tracks `emptyStreak`. After a model response with no visible text, no reasoning and no tool call, the turn appends a synthetic user message with the OpenCode text ("Your previous response had no visible output. Continue and produce a visible response.") and loops. The third consecutive empty response fails the turn. Any non-empty response resets the counter.

### Tool result images (Req 6)
`provider.Message` gains `ToolImages []Image` for `RoleTool`. `agent/request.go` `toolResult` fills it from the tool result's image attachments; for models whose catalog `modalities.input` lacks `image`, it adds a text note instead. Per adapter:

| Adapter | Wire form |
|---|---|
| anthropic | `tool_result.content: [{type:text},{type:image,source:{type:base64,...}}]` |
| bedrock | `toolResult.content: [{text},{image:{format,source:{bytes}}}]` |
| openai Responses | `function_call_output.output: [{type:input_text},{type:input_image,image_url}]` |
| google | `functionResponse` part followed by `inlineData` part |
| openaicompat chat | `tool` message with text, then a `user` message with the image parts |

Requests without tool images produce byte-identical bodies (existing goldens).

### Responses routing (Req 7)
`route` gets a table of providers and model-id rules that mirror OpenCode's route choice for azure, xai and copilot. Adapters pick the protocol per model: `azure` uses `{base}/openai/v1/responses` or the chat path; `xai` uses `/responses` for the models OpenCode sends there; `copilot` uses `/responses` for GPT-5 family models and chat otherwise. The Responses builder in `provider/openai` is shared (`openai.BuildResponses`), so the three adapters reuse it.

### Effort updates (Req 8)
`provider.Request` gains `PrevEffort Effort`. The agent already records the effort of each turn (`recorded_effort`), so `turn.go` sets it from the previous assistant message. `variant` gets `SupportsEffortUpdates(info)` (Claude Opus 5+, Claude 5.1+; GPT-6+ on Responses). When it is true and the effort changed, the adapter inserts a system message at the current position:

- Anthropic: a system block whose text carries the `output_config` effort, as in `anthropic-messages.ts:796,904-913`, and no per-request `output_config` change.
- Responses: a `developer` input item with the new effort.

Models that do not support updates keep the top-level field (current behaviour).

### Gemini cache tokens (Req 9)
`google.go` usage mapping: `Cache = cachedContentTokenCount`, `Input = promptTokenCount - cachedContentTokenCount` (floored at 0).

### Bedrock cache TTL (Req 10)
New `bedrock/cache.go` with `CacheTTL(modelID string) (ttl string, ok bool, supportsCache bool)` ported from `bedrock-cache.ts`. The adapter's cache point builder uses it.

### Quota vs rate limit (Req 11)
`provider/errors.go` gains `KindQuota` (not retryable) next to the existing kinds, and `Classify(status int, body string) ErrKind` ported from `provider-error.ts:165-316`. `FromStatus` calls it for 402, 429 and 403 bodies. `retry.go` already retries by `Retryable()`, so `KindQuota` stops the retry and the provider message is shown.

### Headers (Req 12)
New `provider/httpheaders.go` with `Default(providerID string) http.Header` (User-Agent `bellu/<version>`; OpenRouter also `HTTP-Referer` and `X-Title`), and a merge in which config headers win. Adapters call it when they build a request.

### Media recovery (Req 13)
New `agent/mediarecover.go`: `ShrinkMedia(msgs []provider.Message, step int) ([]provider.Message, bool)` drops images oldest first (first pass replaces tool result images, second pass user images, later passes keep only the newest N) and substitutes a text note. `provider.IsMediaLimit(err)` matches the OpenCode patterns. `turn.go` retries up to 4 times per turn. It works on the request copy; stored messages are not changed.

### Final step (Req 14)
OpenCode does not use an assistant prefill on the last step. It appends a synthetic user message (`MAX_STEPS_PROMPT`: "This is your last step: tools won't run...") and rejects tool calls with "Tools are disabled on the last step" (`llm.ts:48,375`, `step.ts:130`). Bellu is changed to the same: the Final_Step keeps the turn's reasoning setting and the tool list (so the cache prefix stays), appends the synthetic user message, and turns a tool call into an error result. Bellu's reasoning-off setting for the Final_Step stays only for providers whose capability table says reasoning cannot be combined with the final request shape; the exact set is decided by reading `turn.go` against the existing fallback tests in task 2.2.

### Idle precompute (Req 15)
`precompute.go` already holds a summary computed near the ceiling. The change makes the Runner start it when a session becomes idle with context inside the lead, and cancel it when a new prompt arrives (`compaction.ts`). The lead and match rules stay.

### Thought topic (Req 16)
`thought-block.tsx` gets `thoughtTopic(text string): string | undefined`, which returns the first `**bold**` heading when the text starts with one, trimmed to one line. The header renders "Thinking - <topic>" or "Thinking".

### Live parity harness (Req 17)
Layout:

```
tools/liveparity/
  main.go            flags, case list, orchestration, exit code
  cases.go           default cases and key env var table
  proxy.go           recording reverse proxy (Go), redaction
  oracle.go          starts the oracle script, collects its output
  bellu.go           starts `bellu serve` on a temp data dir, runs a prompt over HTTP
  compare.go         field extraction and diff
  report.go          table output and exit code
  oracle/run.ts      Bun script run from /home/ubuntu/opencode-ref
```

Flow per case:
1. Start the Recording_Proxy with a target base URL of the real provider and a capture slot per side.
2. Oracle: `bun run --cwd /home/ubuntu/opencode-ref/packages/cli src/index.ts run --model <provider>/<model> "<prompt>"` with a temp `XDG_*` home and the provider base URL option pointed at the proxy. `oracle/run.ts` writes the OpenCode config (provider options `baseURL`, key from env) and runs the CLI `run` command with a JSON event output. Its exact flags are confirmed against `packages/cli/src/run/run.ts` in task 8.1.
3. Bellu: `bellu serve` with a config whose provider `base_url` is the proxy; create a session and send the same prompt over the HTTP API, wait for idle, read messages.
4. The prompt makes the model call a trivial tool twice (a `read` of a fixture file) so that tool schema, tool ids, text between calls and replayed reasoning appear.
5. `compare.go` extracts from each Recorded_Exchange list: the reasoning fields (`thinking`, `output_config`, `reasoning`, `reasoning_effort`, `generationConfig.thinkingConfig`), the max-token field name and value class, the tool schema shape (names and normalized JSON schema keys), tool call ids (shape class: length and charset), and the reasoning replayed in later requests. Behaviour: status of the first request, whether a second request without reasoning was sent (fallback), text between tool calls, tool names called, finish reasons.
6. A difference in a reasoning or limit field, or a status that is an error on one side only, is a Mismatch. Other differences are listed as notes.

Redaction removes `Authorization`, `x-api-key`, `x-goog-api-key`, `api-key` and any header or query value equal to a key read from the environment; the body is scanned for the key values too.

## Data Models

```go
type Exchange struct {
    Side     string            // "oracle" or "bellu"
    Method   string
    Path     string
    Headers  map[string]string // redacted
    Body     json.RawMessage   // redacted
    Status   int
    Response []byte            // raw stream, redacted
}
type CaseResult struct {
    Case   Case
    Skipped string            // reason, e.g. "no ANTHROPIC_API_KEY"
    Diffs  []Diff
}
type Diff struct {
    Field string; Oracle, Bellu string
    Severity string           // "mismatch" or "note"
}
```

## Error Handling

- Catalog: a failed refresh, bad digest or unreadable cache falls back and records the error; no start-up failure.
- Quota errors end the call and show the provider text; rate limits retry as before.
- Media recovery stops after 4 attempts and returns the provider error.
- Harness: a missing key skips the case; a failed side is reported as a rejection of that side; a failed process start exits with code 2; "skipped: no keys" exits with code 0.

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system-essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

### Property 1: Corrupt cache falls back to bundled

For any byte sequence stored as the Catalog_Cache body with a digest that does not match, loading the Catalog SHALL return the bundled snapshot.

**Validates: Requirements 1.5**

### Property 2: Tier selection

For any model cost with tiers and any input token count, the price used SHALL be that of the highest tier whose threshold the count exceeds, with each omitted field taken from the base price, and the base price when no threshold is exceeded.

**Validates: Requirements 2.2, 2.3, 2.4**

### Property 3: Family prompt selection

For any model id, name and family, the selected Family_Prompt and mode SHALL equal the result of the OpenCode `optimize.ts` rules in their order.

**Validates: Requirements 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9**

### Property 4: Prompt modes compose

For any base prompt and family prompt, `override` SHALL give the family prompt plus the security section, `append` SHALL give the base followed by the family prompt, and `after-first-line` SHALL keep the first line of the base first and the family prompt second.

**Validates: Requirements 3.10, 3.12**

### Property 5: Config prompt is unchanged

For any agent with a prompt set in the configuration and any model, the prompt sent SHALL equal the configured prompt.

**Validates: Requirements 3.11**

### Property 6: Empty-response streak

For any sequence of model responses, the turn SHALL fail with the empty-response error if and only if the sequence has three consecutive Empty_Responses, and each non-empty response SHALL reset the count.

**Validates: Requirements 5.1, 5.2, 5.3**

### Property 7: Requests without tool images are unchanged

For any request whose tool results have no image, the body each Adapter produces SHALL equal the body produced before this change.

**Validates: Requirements 6.8**

### Property 8: Route matches OpenCode

For any provider and model id in the OpenCode route table, the route function SHALL return the same protocol as OpenCode.

**Validates: Requirements 7.5, 7.1, 7.2, 7.3, 7.4**

### Property 9: Effort update only on change

For any sequence of effort values and any model, an Effort_Update SHALL be sent on a turn if and only if the model supports Effort_Updates and the effort differs from the previous turn.

**Validates: Requirements 8.1, 8.2, 8.3, 8.4, 8.5**

### Property 10: Gemini usage split

For any `promptTokenCount` and `cachedContentTokenCount` with cached not above prompt, the usage SHALL report cache-read equal to cached and input equal to prompt minus cached.

**Validates: Requirements 9.1, 9.2, 9.3**

### Property 11: Bedrock TTL eligibility

For any Bedrock model id and requested time-to-live, the cache point SHALL carry the time-to-live if and only if `CacheTTL` says the model is eligible, and SHALL be absent when the model has no cache support.

**Validates: Requirements 10.1, 10.2, 10.3**

### Property 12: Error classification is deterministic and quota is final

For any status and body, classification SHALL return the same kind each time, and for any error classified as a Quota_Error, `Retryable` SHALL be false.

**Validates: Requirements 11.1, 11.2, 11.4, 11.5**

### Property 13: Config headers win

For any provider and any configured header, the sent value SHALL be the configured value, and a default header SHALL be sent when none is configured.

**Validates: Requirements 12.1, 12.2, 12.3**

### Property 14: Media recovery is bounded and non-destructive

For any message history and any sequence of Media_Limit_Errors, the Runner SHALL call the model at most five times, each recovery SHALL not increase the image count of the request, and the stored messages SHALL be unchanged.

**Validates: Requirements 13.1, 13.2, 13.3, 13.4**

### Property 15: Thought topic is one line

For any reasoning text, the topic returned SHALL contain no line break, and SHALL be present if and only if the text starts with a complete bold heading.

**Validates: Requirements 16.1, 16.2, 16.3, 16.4**

### Property 16: No secret in harness output

For any set of key values in the environment and any recorded exchange, the redacted record and the report SHALL contain none of the key values.

**Validates: Requirements 17.3, 17.9**

### Property 17: Comparison flags reasoning and limit differences

For any pair of Recorded_Exchange lists, the comparison SHALL be deterministic, SHALL give no Mismatch for equal lists, and SHALL give a Mismatch when a reasoning field, the max-token field, or the rejection status differs on one side only.

**Validates: Requirements 17.4, 17.5, 17.7, 17.12**

## Testing Strategy

Example and golden tests are required; property tests are optional.

- Unit and golden: catalog cache with `httptest` (ETag, 304, corrupt file), tier fixture from models.dev JSON, family prompt goldens against the OpenCode text files, `build.txt` golden, adapter golden bodies with and without tool images, effort-update goldens, error fixtures per provider body, header tests, precompute with a fake clock, vitest for the thought topic.
- Property tests (rapid for Go, fast-check where the web package already uses it): Properties 1 to 17, 100 or more iterations, each tagged **Feature: opencode-parity-gaps, Property N: <text>**.
- Harness tests use fake recorded exchanges and a fake provider server behind the proxy, so they run with no keys. The live run itself is not a unit test.
- Property-based testing is not used for the Catalog_Cache I/O, adapter paths, or the live run; those use examples and integration runs.
