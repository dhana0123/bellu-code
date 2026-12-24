# Implementation Plan: OpenCode Parity Gaps

## Overview

Language: Go for the backend (`internal/core/...`, `cmd/bellu`, `tools/liveparity`), TypeScript for the web app (`web/packages/app`) and one Bun script for the OpenCode oracle. Reference code is at `/home/ubuntu/opencode-ref/packages`; read the named OpenCode file before porting each slice. Each task keeps `go build ./...` and the tests of the touched packages green. The agent loop structure, session store, HTTP API shape (additive only) and the reasoning-off fallback stay.

Order of work: quick high-impact slices first (prompts, empty response, tool result images, Responses routing, quota errors), the independent catalog and web slices in parallel, the live parity harness built early in parallel and run last. Example and golden tests are part of each required task. Property tests are optional (`*`).

## Tasks

- [x] 1. Prompt layering and build prompt
  - [x] 1.1 Port per-model-family prompt layering
    - Read `core/src/plugin/optimize.ts` and `plugin/system-prompt/*.txt`
    - Copy the nine OpenCode family prompt files to `internal/core/agent/prompts/family/` (embedded)
    - Create `internal/core/agent/promptlayer.go` with `ModelMatch`, `PromptMode` (override, append, after-first-line), `SelectFamilyPrompt` (rules in the order of `optimize.ts`) and `ApplyPrompt`
    - Make `promptFor` in `context.go` return a config prompt unchanged, then apply the family prompt to the agent prompt; keep the Secure Build section when a family prompt overrides
    - Pass the catalog family and model name to the selection where the caller has them
    - Add golden tests for each family file and example tests for each rule and mode
    - _Requirements: 3.1, 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9, 3.10, 3.11, 3.12_
  - [x] 1.2 Update `build.txt` and add the shell guidance
    - Remove the "Narrate as you work..." line at `internal/core/agent/prompts/build.txt:35`
    - Add the shell note from `core/src/session/system-prompt.ts:24` (no chaining with `echo "===="` or `printf '---'`) to the `shell` entry that `toolGuidance` sends only when the shell tool is offered
    - Leave every other line of `build.txt` unchanged; add a test that the line is gone, the note is present with the shell tool and absent without it
    - _Requirements: 4.1, 4.2, 4.3_
  - [x]* 1.3 Write property tests for prompt layering
    - **Property 3: Family prompt selection**
    - **Property 4: Prompt modes compose**
    - **Property 5: Config prompt is unchanged**
    - **Validates: Requirements 3.2-3.12**

- [x] 2. Agent loop recovery
  - [x] 2.1 Add empty-response continuation
    - Read `core/src/session/runner/llm.ts` (`CONTINUE_AFTER_EMPTY_RESPONSE`, `hasVisibleAssistantOutput`)
    - In `internal/core/agent/turn.go` count consecutive Empty_Responses, append the OpenCode continuation message, call the model again, fail the turn at three in a row, reset on a non-empty response
    - Add example tests with the fake provider for one, two, three empty responses and a reset
    - _Requirements: 5.1, 5.2, 5.3_
  - [x] 2.2 Port the last-step handling and keep reasoning
    - Read `runner/llm.ts:48,375` (`MAX_STEPS_PROMPT`) and `runner/step.ts:130`
    - Change the Final_Step of `turn.go` to append the synthetic last-step user message, keep the turn's reasoning setting and the tool list, and turn a tool call into an error result
    - Keep reasoning off for the Final_Step only where an existing provider test shows it is required; document the exception in a code comment
    - Add example tests for Anthropic with thinking, an OpenAI-compatible model, and a tool call on the last step
    - _Requirements: 14.1, 14.2, 14.3_
  - [x] 2.3 Start precompute when the session is idle
    - Read `core/src/session/compaction.ts` (precompute)
    - In `internal/core/agent/precompute.go` and `runner.go` start the background summary when a session goes idle within the lead of the ceiling, cancel it on a new prompt, record failures
    - Add example tests with a fake clock and fake provider for start, use at compaction, cancel and failure
    - _Requirements: 15.1, 15.2, 15.3, 15.4_
  - [x] 2.4 Add media-limit recovery
    - Read `runner/step.ts` (media trimming around line 250) and `runner/llm.ts:46` (`MAX_MEDIA_RECOVERIES = 4`)
    - Add `provider.IsMediaLimit(err)` and `internal/core/agent/mediarecover.go` (`ShrinkMedia`, oldest first, text note in place of an image)
    - In `turn.go` retry up to four times on a request copy; stored messages stay unchanged
    - Add example tests for recovery, the cap of four, and unchanged stored messages
    - _Requirements: 13.1, 13.2, 13.3, 13.4_
  - [x]* 2.5 Write property tests for the loop
    - **Property 6: Empty-response streak**
    - **Property 14: Media recovery is bounded and non-destructive**
    - **Validates: Requirements 5.1, 5.2, 5.3, 13.1, 13.2, 13.3, 13.4**

- [x] 3. Images in tool results
  - [x] 3.1 Carry tool result images through the request
    - Add `ToolImages []Image` to `provider.Message` for tool messages
    - In `internal/core/agent/request.go` `toolResult`, fill it from the tool result images; for models without image input add a text note instead
    - Add example tests for both cases and for results without images
    - _Requirements: 6.1, 6.7, 6.8_
  - [x] 3.2 Encode tool result images in every adapter
    - Read `openai-chat.ts` (`lowerToolMessages`), `anthropic-messages.ts`, `gemini.ts`, `openai-responses.ts`
    - Implement in `anthropic`, `bedrock`, `openai` (Responses), `google` and `openaicompat` as in the design table
    - Add a golden body test per adapter with an image and confirm the existing no-image goldens do not change
    - _Requirements: 6.2, 6.3, 6.4, 6.5, 6.6, 6.8_
  - [x]* 3.3 Write property test for unchanged bodies
    - **Property 7: Requests without tool images are unchanged**
    - **Validates: Requirements 6.8**

- [x] 4. Provider routing, usage, errors and headers
  - [x] 4.1 Route Azure, xAI and Copilot to the Responses API
    - Read OpenCode `ai/src/route`, `providers/azure.ts`, `providers/xai.ts`, `providers/github-copilot.ts`
    - Extend `internal/core/provider/route` with the per-provider, per-model table; share the Responses body builder from `provider/openai`; switch the paths in `azure`, `xai`, `copilot`; keep chat for models that need it
    - Add route table tests and adapter path tests for both protocols
    - _Requirements: 7.1, 7.2, 7.3, 7.4, 7.5_
  - [x] 4.2 Split quota from rate-limit errors
    - Read `ai/src/provider-error.ts:165-316`
    - Add `KindQuota` and `Classify` to `internal/core/provider/errors.go`; make quota non-retryable in `agent/retry.go` and show the provider message
    - Add fixture tests per provider body (Anthropic, OpenAI, Google, OpenRouter, DeepSeek) and a retry test
    - _Requirements: 11.1, 11.2, 11.3, 11.4, 11.5_
  - [x] 4.3 Read Google cache-read tokens
    - In `internal/core/provider/google/google.go` map `cachedContentTokenCount` to cache-read and subtract it from input
    - Add example tests with and without the field
    - _Requirements: 9.1, 9.2, 9.3_
  - [x] 4.4 Add Bedrock cache TTL eligibility
    - Read `ai/src/protocols/utils/bedrock-cache.ts`
    - Add `internal/core/provider/bedrock/cache.go` and use it where `bedrock.go` builds cache points
    - Add example tests for eligible, ineligible and unsupported models, plus a golden body
    - _Requirements: 10.1, 10.2, 10.3_
  - [x] 4.5 Send OpenRouter attribution and User-Agent headers
    - Add `internal/core/provider/httpheaders.go` (defaults, config headers win) and call it from each adapter constructor or request builder
    - OpenRouter sends `HTTP-Referer`, `X-Title`, `User-Agent`; other providers send a Bellu `User-Agent` where OpenCode sends one
    - Add example tests per adapter and a check that credential values are not logged
    - _Requirements: 12.1, 12.2, 12.3, 12.4_
  - [x]* 4.6 Write property tests for providers
    - **Property 8: Route matches OpenCode**
    - **Property 10: Gemini usage split**
    - **Property 11: Bedrock TTL eligibility**
    - **Property 12: Error classification is deterministic and quota is final**
    - **Property 13: Config headers win**
    - **Validates: Requirements 7.1-7.5, 9.1-9.3, 10.1-10.3, 11.1-11.5, 12.1-12.3**

- [x] 5. Per-turn effort updates
  - [x] 5.1 Send effort updates as messages
    - Read `ai/src/effort-updates.ts`, `anthropic-messages.ts:796,904-913`, `openai-responses.ts`
    - Add `PrevEffort` to `provider.Request`, set it in `turn.go` from the previous turn, add `variant.SupportsEffortUpdates`
    - In `anthropic` (Claude Opus 5+, Claude 5.1+) and `openai` Responses (GPT-6+) emit the update message when the effort changed; other models keep the current field
    - Add golden tests for changed, unchanged and unsupported cases
    - _Requirements: 8.1, 8.2, 8.3, 8.4, 8.5_
  - [x]* 5.2 Write property test for effort updates
    - **Property 9: Effort update only on change**
    - **Validates: Requirements 8.1-8.5**

- [x] 6. Catalog cost tiers and disk cache
  - [x] 6.1 Parse cost tiers from models.dev
    - In `internal/core/catalog/modelsdev.go` and `catalog.go` map `context_over_200k` and `tiers` to `Cost.Tiers`; expose them as an additive optional field in the model JSON and update `api/openapi.json`
    - Add a fixture test from a models.dev excerpt
    - _Requirements: 2.1, 2.5_
  - [x] 6.2 Use cost tiers in session pricing
    - Read `ai/src/cost.ts`
    - Add tier selection to `internal/core/session/cost.go`, falling back per field to the base price
    - Add example tests below, at and above the threshold, with a partial tier
    - _Requirements: 2.2, 2.3, 2.4_
  - [x] 6.3 Add the catalog disk cache
    - Read `core/src/models-dev.ts` (populate, refresh)
    - Add `internal/core/catalog/cache.go`; add `Options.CacheDir` (Bellu data dir, set from `cmd/bellu/serve.go`); load the cache before the first refresh, send `If-None-Match`, handle 304, atomic write, bundled fallback, keep the old document on error
    - Add `httptest` tests for 200, 304, corrupt file, missing file and failed refresh
    - _Requirements: 1.1, 1.2, 1.3, 1.4, 1.5, 1.6, 1.7_
  - [x]* 6.4 Write property tests for the catalog
    - **Property 1: Corrupt cache falls back to bundled**
    - **Property 2: Tier selection**
    - **Validates: Requirements 1.5, 2.2, 2.3, 2.4**

- [x] 7. Timeline thinking topic
  - [x] 7.1 Show "Thinking - <topic>" in the thought block
    - In `web/packages/app/src/session/tools/thought-block.tsx` add `thoughtTopic` and render the heading; show "Thinking" while streaming without a complete heading
    - Extend `thought-block.test.tsx` with heading, no heading, streaming and multi-line cases
    - _Requirements: 16.1, 16.2, 16.3, 16.4_
  - [x]* 7.2 Write property test for the topic
    - **Property 15: Thought topic is one line**
    - **Validates: Requirements 16.1-16.4**

- [x] 8. Live differential parity harness
  - [x] 8.1 Write the OpenCode oracle script
    - Read `packages/cli/src/run/run.ts` and `commands/handlers/run.ts` to find the non-interactive `run` entrypoint and its flags
    - Create `tools/liveparity/oracle/run.ts` that writes a temp OpenCode config (provider base URL = proxy, key from env), runs the CLI `run` with a prompt and model, and prints the final events as JSON; it prints no key value
    - Add a Go wrapper `tools/liveparity/oracle.go` that starts it with `bun` from `/home/ubuntu/opencode-ref` and a temp home
    - _Requirements: 17.1, 17.2, 17.9_
  - [x] 8.2 Build the recording proxy and the Bellu driver
    - Create `tools/liveparity/proxy.go` (Go reverse proxy that forwards to the real provider, records method, path, headers, body and streamed response, redacts credential headers and env key values)
    - Create `tools/liveparity/bellu.go` that starts `bellu serve` with a temp data dir and provider `base_url` at the proxy, creates a session, sends the prompt over HTTP, waits for idle and reads the messages
    - Add tests with a fake upstream: forwarding, streaming, redaction
    - _Requirements: 17.1, 17.2, 17.3, 17.9_
  - [x] 8.3 Implement cases, comparison, report and exit code
    - Create `tools/liveparity/cases.go` (default cases and key env table), `compare.go` (reasoning fields, max-token field, tool schema shape, tool call ids, replayed reasoning; behaviour: acceptance, fallback, text between tool calls, tool calls, finish reasons), `report.go` (diff table, skipped list, "skipped: no keys") and `main.go` (flags, exit 0 for no keys or no mismatch, 1 for a mismatch, 2 for a tool failure)
    - Add golden tests of `compare` and `report` with fixture exchanges (equal, reasoning field differs, one-sided rejection, no keys)
    - _Requirements: 17.4, 17.5, 17.6, 17.7, 17.8, 17.10, 17.11, 17.12_
  - [x]* 8.4 Write property tests for the harness
    - **Property 16: No secret in harness output**
    - **Property 17: Comparison flags reasoning and limit differences**
    - **Validates: Requirements 17.3, 17.4, 17.5, 17.7, 17.9, 17.12**
  - [x] 8.5 Run the harness and record results
    - Run `go run ./tools/liveparity` with the keys in the environment; when no key is set, record "skipped: no keys" and do not fail
    - Add a "Live differential results" section to `docs/opencode-parity.md` with the diff table, the date, the skipped cases, and fix any Mismatch it reports in the slice that owns it (or list it as open with a reason)
    - _Requirements: 17.6, 17.7, 17.8, 17.11_

- [x] 9. Checkpoint - Ensure all tests pass
  - Ensure all tests pass, ask the user if questions arise.

- [x] 10. Final verification
  - [x] 10.1 Run the full checks
    - Run `go build ./...`, `go vet ./...` and `go test` for every touched package (`internal/core/agent`, `catalog`, `session`, `provider/...`, `tools/liveparity`, `cmd/bellu`)
    - In `web`, run `vitest --run` and the typecheck for `web/packages/app`
    - Fix any failure and update `docs/opencode-parity.md` gap statuses
    - _Requirements: 1.1-17.12_

- [x] 11. Offline differential parity run (no API keys)
  - [x] 11.1 Add a fake-provider mode to the live parity harness
    - Add `tools/liveparity/fakeprovider.go`: an httptest-style local server that speaks the wire protocols of Anthropic Messages, OpenAI Responses, OpenAI Chat Completions (also used for DeepSeek, Groq, OpenRouter) and Gemini generateContent/streamGenerateContent, accepts any key, and replies with a scripted stream per request: first a short reasoning part plus a `read` tool call for hello.txt, then after the tool result a second `read` tool call for world.txt with text before it, then a final text "done" with stop. Stream formats must match each provider's real SSE format closely enough that OpenCode and Bellu both parse them.
    - Add a `--fake` flag to `main.go`: the proxy targets the fake server instead of the real provider, both sides get a fake key (e.g. `fake-key-for-parity`), the no-keys skip is bypassed, and the report header says "fake provider (request-shape parity only)".
    - Tests: the fake server streams parse with Bellu's own adapters (anthropic, openai, openaicompat, google) for each scripted step.
    - _Requirements: 17.1, 17.2, 17.4, 17.5_
  - [x] 11.2 Run the offline differential and fix mismatches
    - Run `go run ./tools/liveparity --fake` for the default cases (OpenCode still needs network for its models.dev catalog fetch; no provider keys)
    - Paste the report into a new "Offline differential results (fake provider)" subsection of `docs/opencode-parity.md` section 12 with the date
    - For each Mismatch, fix it in the Bellu code that owns it, with a test, or list it as open with a reason (for example an OpenCode-side difference caused by the fake provider itself)
    - _Requirements: 17.4, 17.5, 17.6, 17.7_

## Notes

- Tasks marked with `*` are optional and can be skipped for a faster MVP
- Each task names the OpenCode file to read first; the port follows OpenCode behaviour in idiomatic Go
- Waves keep tasks that edit the same files apart (turn.go: 2.1, 2.2, 2.4; adapters: 4.3, 4.4, 3.2, 4.1, 5.1, 4.5)
- The live run (8.5) needs provider keys and network; without keys it records "skipped: no keys" and the spec still passes

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1", "2.1", "2.3", "3.1", "4.2", "4.3", "4.4", "6.1", "7.1", "8.1", "8.2"] },
    { "id": 1, "tasks": ["1.2", "1.3", "2.2", "3.2", "6.2", "6.3", "7.2", "8.3"] },
    { "id": 2, "tasks": ["2.4", "3.3", "4.1", "6.4"] },
    { "id": 3, "tasks": ["2.5", "5.1", "8.4"] },
    { "id": 4, "tasks": ["4.5", "5.2"] },
    { "id": 5, "tasks": ["4.6", "8.5"] },
    { "id": 6, "tasks": ["10.1"] },
    { "id": 7, "tasks": ["11.1"] },
    { "id": 8, "tasks": ["11.2"] }
  ]
}
```
