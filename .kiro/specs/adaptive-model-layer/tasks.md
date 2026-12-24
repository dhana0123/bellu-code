# Implementation Plan: Adaptive Model Layer

## Overview

Language: Go for the backend (`internal/core/...`, `cmd/bellu`, `tools/...`) and TypeScript for the web app (`web/packages/app`). Each step keeps `go build ./...` and the tests of the touched packages green.

Order of work:

1. The Claude 4.6+ adaptive thinking fix for Anthropic and Bedrock (variant resolver, wire translators, adapter wiring) and the `rows.ts` `tool_calls` finish hiding come first, because they fix the visible bug.
2. Catalog fields, routing with registry fallback and credentials, effort list API and composer, output limit.
3. openaicompat replay, tool call ids and Mistral rules, the Gemini schema normalizer, migration of the remaining adapters, and removal of `provider/reasoning`.
4. Golden generator tools (`tools/genpackages`, `tools/variantgolden`), golden tests and final checks.

Property-based tests and the live smoke test are optional (`*`). Example tests and golden tests are required.

## Tasks

- [x] 1. Provider model types and effort values
  - [x] 1.1 Add `ModelInfo`, `Support`, `Request.Info` and the extended `Effort` values
    - Create `internal/core/provider/model.go` with `SupportType`, `Support`, `ModelInfo`
    - Add `Info *ModelInfo` to `provider.Request`
    - Add `EffortOff`, `EffortNoReasoning` (`"none"`), `EffortMinimal`, `EffortXHigh`, `EffortMax` next to the existing values. Keep `EffortNone = ""`
    - Extend `ParseEffort` to accept exactly `off`, `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`, and add `Effort.Rank()`
    - Keep existing callers compiling and update their effort tables
    - _Requirements: 5.1, 4.1_

  - [x]* 1.2 Write property test for effort parsing
    - **Property 9: Effort parsing accepts exactly the defined values**
    - **Validates: Requirements 5.1**

- [x] 2. Reasoning_Resolver: `internal/core/provider/variant`
  - [x] 2.1 Implement the resolver core and the Anthropic and Bedrock protocols
    - Create `variant.go` with `Variant`, `Resolve`, `protocolFor`, `SupportsOf`, `Select` (clamp to the nearest listed effort, ties lower, `off` and `none` select the `none` variant), `Efforts`, `DefaultEffort`, `InfoFor`, and the per-key cache
    - Create `helpers.go` with `efforts`, `toggle`, `thinking`, `thinkingBudget`, `budgets`, `thinkingBody`, `merge`, `valuesOr`
    - Create `claude.go` with `claudeInfo` (same two regular expressions as `variant.ts`), `manualThinking`, `anthropicMessages` and `bedrockConverse` (Claude 4.6+ adaptive, Claude 3.7 and 4.0 to 4.5 budgets capped at 32000, Opus 4.5 budget `min(16000, output-1)`, `none` handling for always-thinking models, Nova 2, gpt-oss, `openai.*`, `xai.*`)
    - _Requirements: 4.1, 4.2, 4.3, 4.4, 4.5, 4.6, 4.7, 4.8, 4.9, 4.17, 4.18, 5.3, 5.8_

  - [x] 2.2 Implement the remaining protocols and provider dialects
    - Create `protocols.go` with `gemini`, `openaiResponses`, `openaiChat`, `openaiCompatible`, `openrouter`, `deepseekChat`, `moonshotChat`, `zaiChat`, `alibabaChat`, `minimaxMessages`, `cohere` and the other functions of `variant.ts` in Go case, plus the `API_PROTOCOLS` and `PROVIDER_API_PROTOCOLS` lookups
    - Cover the Gemini toggle (`thinkingBudget` 0 or -1) and effort (`includeThoughts`, `thinkingLevel`) forms, Responses with `none`, `minimal`, `xhigh`, and the unknown OpenAI-compatible fallback to `reasoning_effort`
    - _Requirements: 4.10, 4.11, 4.12, 4.13, 4.14, 4.15, 4.16, 4.17, 4.18_

  - [x] 2.3 Implement the wire translators
    - Create `wire.go` with `AnthropicWire`, `BedrockWire`, `GoogleWire`, `ResponsesWire`, `ChatWire` and `Merge`
    - `AnthropicWire` maps `thinking{type,display,budgetTokens}` to `thinking{type,display,budget_tokens}` and `effort` to `output_config.effort`
    - _Requirements: 4.2, 4.7, 4.10, 4.12, 4.13, 4.16_

  - [x]* 2.4 Write property tests for selection and effort lists
    - **Property 7: Selection stays within the model's effort list**
    - **Property 8: Effort list derives from options and protocol defaults**
    - **Validates: Requirements 4.17, 4.18, 5.3, 5.7, 5.8**

  - [x]* 2.5 Write property tests for Claude resolution
    - **Property 10: Anthropic adaptive thinking for Claude 4.6 and later**
    - **Property 11: Manual Claude budgets stay under the ceiling**
    - **Property 12: Bedrock Claude fields follow the model version**
    - **Validates: Requirements 4.2, 4.3, 4.4, 4.7, 4.8**

  - [x]* 2.6 Write property test for effort-style wire output
    - **Property 13: Effort reaches the wire for effort-style protocols**
    - **Validates: Requirements 4.10, 4.12, 4.13, 4.16**

- [x] 3. Wire Claude adaptive thinking into the Anthropic and Bedrock adapters
  - [x] 3.1 Switch the Anthropic adapter to `variant.Select` and `AnthropicWire`
    - Replace the call to `provider/reasoning` in `internal/core/provider/anthropic/anthropic.go` with `variant.InfoFor(req, variant.PkgAnthropic)`, `Select` and `AnthropicWire`
    - Merge `output_config` with a caller value (effort key wins), keep `fitThinking` for `enabled` budgets, keep `ReasoningSent` set exactly when a key was written
    - _Requirements: 4.2, 4.3, 4.4, 4.5, 4.6, 6.8, 11.1_

  - [x] 3.2 Switch the Bedrock adapter to `variant.Select` and `BedrockWire`
    - Replace the `reasoning.Merge(... reasoning.Bedrock ...)` path in `internal/core/provider/bedrock/bedrock.go`
    - Keep `thinkingFields`, `applyBindingDefault` and the beta header handling. Keep `effortFields` only for a caller-supplied `Options["effort"]`
    - Set `ReasoningSent` for non-Claude families that now receive fields
    - _Requirements: 4.7, 4.8, 4.9, 11.1_

  - [x] 3.3 Carry `ModelInfo` from the resolver into the request
    - Add `Info *provider.ModelInfo` to `agent.ResolvedModel` and an optional `ModelInfoResolver` extension (like `ImageResolver`)
    - Implement `modelpick.Resolver.Info(pid, mid)` from the current catalog fields (id, family, limits, `Reasoning`, `Supports` nil for now)
    - In `turn.go` set `req.Info` next to `req.Reasoning`. Leave `StepEffort`, `RecordEffort` and the fallback code unchanged
    - _Requirements: 4.1, 11.1, 11.3_

  - [x]* 3.4 Write golden and property tests for the Anthropic and Bedrock adapters
    - Golden request bodies for Claude 3.7, Claude 4.5, Opus 4.5 and Claude 4.6 on Anthropic, and Claude 4.6 and Nova 2 on Bedrock (`testdata/golden_body_*.json`)
    - **Property 15: Reasoning-off retry stays possible**
    - **Validates: Requirements 11.1, 12.1, 12.2**

- [x] 4. Hide `tool_calls` finish rows in the Timeline
  - [x] 4.1 Hide `finish` parts with reason `tool_calls` in `rows.ts`
    - In `web/packages/app/src/session/logic/rows.ts` extend `categoryOf` so a `finish` part with reason `tool_calls` gets the hidden category, and make `toRows` skip it without calling `flush()`
    - Other finish reasons keep their current rendering
    - _Requirements: 10.1, 10.2, 10.3, 10.4_

  - [x] 4.2 Write the `rows.ts` example test for finish hiding
    - Add `rows-finish.test.ts` covering: tool_calls finish omitted, two tool rows around it share one group, `stop` and `length` finish rows still render
    - Run in single-run mode (`vitest --run`)
    - _Requirements: 10.1, 10.2, 10.3, 12.6_

  - [x]* 4.3 Write property test for tool-call finish hiding
    - **Property 26: Tool-call finish rows are hidden and do not split groups**
    - **Validates: Requirements 10.1, 10.2, 10.3, 12.6**

- [x] 5. Checkpoint - Ensure all tests pass
  - Ensure all tests pass, ask the user if questions arise.

- [x] 6. Catalog metadata
  - [x] 6.1 Add the extended fields and the models.dev parser changes
    - In `internal/core/catalog/catalog.go` add `Family`, `Status`, `Route`, `Supports`, `ReasoningField`, `MaxTokensField` to `Model`, add `RouteFields` and `Support`, and add `NPM`, `API`, `Env` to `SnapshotProvider`
    - In `modelsdev.go` add `reasoningSupports`, `interleavedField`, `effectiveRoute`, read provider `npm`, `api`, `env` and the model-level `provider` override, exclude `deprecated`, keep `alpha` and `beta`
    - Absent fields decode to zero values and a model that fails to decode is skipped
    - _Requirements: 1.1, 1.2, 1.3, 1.4, 1.5, 1.6, 1.7_

  - [x] 6.2 Share one model builder between the live and bundled layouts
    - Add `finishModel(pid, mid, fields)` and make both the models.dev decoder and the `wireModel` decoder call it
    - Extend `wireModel` and the bundled `models.json` layout with the new optional fields, copy them in `Merge` and `clone`, and keep the bundled snapshot as the fallback when the live fetch fails
    - Keep `applyOverride` unchanged except for the optional `max_tokens_field` option
    - _Requirements: 1.8, 6.6, 6.7, 11.4_

  - [x]* 6.3 Write property tests for catalog parsing
    - **Property 1: Catalog parsing keeps routing and reasoning metadata**
    - **Property 2: Deprecated models are excluded, alpha and beta models are kept**
    - **Property 3: Parsing tolerates missing fields and both layouts agree**
    - **Validates: Requirements 1.1, 1.2, 1.3, 1.4, 1.5, 1.6, 1.7, 1.8**

- [x] 7. Routing by SDK package, registry fallback and credentials
  - [x] 7.1 Create the `provider/route` package
    - Add `native.go` (`Native`, `PACKAGES`, `HOSTS`), `route.go` (`API`, `Route`, `Compat`, `Resolve`, `Routable`, `AdapterFor`, `buildsOwnURL`) and an initial `packages_gen.go` with the table rows of the design (replaced by the generator in task 13.1)
    - Not routable: cohere, google-vertex, vercel gateway, cloudflare gateways, venice, SAP, GitLab, watsonx
    - _Requirements: 2.1, 2.2, 2.3, 2.4, 2.5, 2.7, 2.8, 2.12_

  - [x] 7.2 Add the registry fallback and `route.Provider`
    - Add `Fallback` and `Registry.SetFallback`, with registered providers winning in `Get`. `IDs()` and `Available()` keep listing registered providers only
    - Create `route/provider.go` with `Config`, `Factory`, `Provider.Stream` (adapter cache per provider, package and base URL), `Configured()` and the `KindUnknownModel` error for unroutable packages
    - Add `ID` to the openai and google adapter configs and `Compat` and `Mistral` fields to the openaicompat config (behavior follows in task 10)
    - _Requirements: 2.5, 2.6, 2.7, 2.8, 2.9_

  - [x] 7.3 Read credentials from the catalog `env` list
    - In `cmd/bellu/keyproviders.go` make `keyEnv` return `providers.<id>.env`, then the built-in names, then the catalog `env` list. A configured key wins over the environment
    - Make sure no key value reaches logs or provider status responses
    - _Requirements: 3.1, 3.2, 3.3, 3.5_

  - [x] 7.4 Wire the fallback, routable filtering and Custom_Provider
    - Install `route.Factory` in `cmd/bellu` and in `all.Register`, keeping the dedicated openrouter, bellu, xai, azure, github-copilot, local and bedrock providers
    - Add the optional `Routable(pid, mid)` input to `modelpick.Resolver` and use it in `Usable` and `available`
    - Serve `providers.<id>.endpoint` through openaicompat and list the declared model ids under the provider
    - _Requirements: 2.6, 2.8, 2.9, 2.10, 2.11, 2.12, 3.4_

  - [x]* 7.5 Write property tests for routing and credentials
    - **Property 4: Usability follows routability and credentials**
    - **Property 5: Catalog base URL is where requests go**
    - **Property 6: Environment credential order**
    - **Validates: Requirements 2.6, 2.7, 2.8, 3.1, 3.2, 3.3, 3.4**

  - [x] 7.6 Write example tests for the registry and credentials
    - One test row per package in the Protocol_Registry table, dedicated providers win over the fallback, watsonx, SAP, GitLab and Venice are not usable, Custom_Provider endpoint through `httptest`
    - Provider list JSON never contains the value of a set key variable
    - _Requirements: 2.1, 2.2, 2.3, 2.4, 2.5, 2.9, 2.10, 2.11, 2.12, 3.5_

- [x] 8. Effort list API and composer
  - [x] 8.1 Fill `ModelInfo` from the catalog and expose effort lists
    - In `modelpick` convert `catalog.Support` to `provider.Support`, fill `Package` through `route.Resolve`, `ReasoningField` and `MaxTokensField`
    - Add `Resolver.Efforts(pid, mid)` calling `variant.Efforts`
    - _Requirements: 4.17, 5.2, 5.3_

  - [x] 8.2 Add `efforts` to `GET /api/model` and update prompt validation
    - Add `Efforts []string` to `ModelEntry` in `internal/core/httpapi`, fill it in `modelList` (empty array for models without reasoning), update `api/openapi.json` and regenerate `web/packages/client` with `pnpm run clientgen`
    - Change the `promptEffort` error message to list the eight accepted values and update `prompt_effort_test.go`. A known value outside the model list is accepted and clamped by `variant.Select`
    - _Requirements: 5.2, 5.7_

  - [x] 8.3 Show the per-model effort list in the Composer
    - In `composer/logic/picks.ts` add `ALL_EFFORTS`, `effortsOf`, `effortFor`. In `composer/options.tsx` and `composer.tsx` render exactly the model's list, reset an effort the new list lacks to the list default, and hide the control when the list is empty
    - Label a list of exactly `off` and `medium` as "Off" and "On"
    - _Requirements: 5.4, 5.5, 5.6_

  - [x] 8.4 Write tests for the composer effort logic and the model list API
    - Vitest (`--run`) cases for `effortsOf`, `effortFor` and the hidden control. Go test that `GET /api/model` returns `efforts` for a reasoning model and `[]` for a plain one
    - _Requirements: 5.2, 5.4, 5.5, 5.6_

- [x] 9. Output token limit
  - [x] 9.1 Compute the Output_Limit and set `MaxOut` on main turns
    - Create `internal/core/agent/outputlimit.go` with `OutputLimitFor` (default 32000, cap 256000, floor 1024, fit to the remaining context with 15% estimate error and 1% headroom)
    - In `turn.go` set `req.MaxOut` after `BuildRequest` when no explicit value exists. Leave `MaxOut` in `titles.go`, `compaction.go` and `summary.go` unchanged
    - _Requirements: 6.1, 6.2, 6.3, 6.4, 6.5, 6.10_

  - [x] 9.2 Write adapter and agent tests for `MaxOut`
    - A fake provider sees `MaxOut` equal to `OutputLimitFor(...)` on a main step and the original values on title and compaction requests
    - Anthropic uses the value instead of the 32000 fallback and fits the thinking budget below it. The openai, google and bedrock adapters send it in their protocol field
    - _Requirements: 6.1, 6.8, 6.9, 6.10_

  - [x]* 9.3 Write property test for the output limit bounds
    - **Property 16: Output limit is bounded and fitted**
    - **Validates: Requirements 6.2, 6.3, 6.4, 6.5**

- [x] 10. openaicompat: variants, token field, reasoning replay, tool call ids, Mistral rules
  - [x] 10.1 Use `variant.Select` and `ChatWire` and honor `MaxTokensField`
    - In `openaicompat.go` replace `reasoning.Compat` with `InfoFor(req, ...openai-compatible)`, `Select` and `ChatWire`
    - Write `MaxOut` into `Info.MaxTokensField`, or `max_tokens` when unset
    - _Requirements: 4.13, 4.14, 4.15, 4.16, 6.6, 6.7_

  - [x] 10.2 Add reasoning replay (`replay.go`)
    - Add `reasoningDelta`, `detail`, `appendDetails` and `lowerReasoning`. Read `reasoning_content`, `reasoning`, `reasoning_text` and `reasoning_details`. Store details in `ReasoningEnd.Signature`
    - Replay into the `Interleaved_Field` of the model, omit it when unset, keep OpenRouter details unchanged, omit it all when `Reasoning == EffortNone`
    - _Requirements: 7.1, 7.2, 7.3, 7.4, 7.5_

  - [x] 10.3 Add tool call id rewriting and Mistral rules (`toolid.go`, `mistral.go`)
    - `idNormalizer` and `familyOf` for Mistral (9 alphanumeric), Claude (`A-Za-z0-9_-`) and OpenAI (at most 40). Injective per request and identical for a call and its result
    - `mistralRules` inserts an assistant message between a tool result and a user message and merges adjacent user messages
    - _Requirements: 8.1, 8.2, 8.3, 8.4, 8.5, 8.6, 8.7_

  - [x] 10.4 Wire replay, id rewriting and Mistral rules into the request builder
    - Apply `lowerReasoning`, the id normalizer and `mistralRules` in `openaicompat.go`, and parse reasoning fields in the stream decoder
    - Switch Mistral on from the model id family list or `Config.Mistral`
    - _Requirements: 7.1, 7.2, 7.3, 7.4, 7.5, 8.1, 8.2, 8.3, 8.4, 8.5, 8.6, 8.7_

  - [x]* 10.5 Write property tests for token field and reasoning replay
    - **Property 17: Output limit is written to the declared field**
    - **Property 18: Reasoning is read from every accepted field**
    - **Property 19: Reasoning replay follows the declared field**
    - **Property 20: Reasoning details round trip**
    - **Validates: Requirements 6.6, 6.7, 6.8, 7.1, 7.2, 7.3, 7.4, 7.5**

  - [x]* 10.6 Write property tests for tool call ids and Mistral order
    - **Property 21: Tool call ids match the family pattern**
    - **Property 22: Tool call id rewriting is consistent and injective**
    - **Property 23: Mistral message order**
    - **Validates: Requirements 8.1, 8.2, 8.3, 8.4, 8.5, 8.6, 8.7**

  - [x] 10.7 Write example tests for openaicompat
    - DeepSeek replay with an empty `reasoning_content`, OpenRouter `reasoning_details` echo, a Mistral history with a tool result followed by a user message, and a fallback turn that omits replay
    - _Requirements: 7.2, 7.4, 7.5, 8.6, 8.7_

- [x] 11. Gemini schema normalizer and migration of the Google and OpenAI adapters
  - [x] 11.1 Implement `NormalizeSchema`
    - Create `internal/core/provider/google/schema.go` with `NormalizeSchema`, `normalizeNode`, `cutLoops`, `schemaMaps`, `valueKeys`
    - Drop `required` entries without a property, convert tuple `items` to `prefixItems`, cut recursive `$ref` to `{}`, convert boolean exclusive bounds, leave `const`, `default`, `enum`, `examples` untouched, return a new map and `{}` for a non-map
    - _Requirements: 9.1, 9.2, 9.3, 9.5, 9.6_

  - [x]* 11.2 Write property tests for the normalizer
    - **Property 24: Normalized Gemini schemas are valid**
    - **Property 25: Schema normalization is idempotent and keeps valid schemas**
    - **Validates: Requirements 9.1, 9.2, 9.3, 9.5, 9.6**

  - [x] 11.3 Use the normalizer and `variant` in the Google adapter
    - In `google.go` call `NormalizeSchema` where tool schemas are written and replace `reasoning.Google` with `variant.Select` and `GoogleWire`. Keep `fitThinking` for positive budgets and leave `0` and `-1` alone
    - _Requirements: 4.10, 4.11, 5.8, 6.9, 9.1, 9.2, 9.3_

  - [x] 11.4 Use `variant` in the OpenAI Responses adapter
    - In `openai.go` replace `reasoningpkg.OpenAIResponses` with `variant.Select` and `ResponsesWire`. Keep the encrypted content include and `max_output_tokens`
    - _Requirements: 4.12, 5.8, 6.9_

- [x] 12. Remove the old reasoning package
  - [x] 12.1 Delete `internal/core/provider/reasoning` and fix remaining callers
    - Search for remaining imports (openrouter, xai, azure, bellu, copilot, local, tests), move `Merge` users to `variant.Merge`, delete the package and its tests
    - _Requirements: 4.19_

- [x] 13. Golden generator tools and golden tests
  - [x] 13.1 Add `tools/genpackages`
    - Generator that reads `provider-packages.generated.ts` from the OpenCode checkout and writes `internal/core/provider/route/packages_gen.go` with the header `Code generated ... DO NOT EDIT.` Regenerate the file and keep the route tests green
    - _Requirements: 2.5, 2.12_

  - [x] 13.2 Add `tools/variantgolden`
    - `gen.ts` (run with `bun` in `opencode-ref/packages/core`) imports `Variant.resolve` and `GeminiJsonSchema.normalize` and writes `variant/testdata/opencode_variants.json` and `google/testdata/opencode_schema.json` for the fixed model table and shared schemas
    - _Requirements: 12.3, 9.4_

  - [x] 13.3 Write golden tests for all five protocols
    - Read the generated JSON in `variant` and `google` tests and compare ids, settings and bodies
    - Request-body goldens for Gemini 2.5 and 3, a GPT-5 class model on Responses, DeepSeek and one OpenAI-compatible host on Chat Completions, in addition to the Anthropic and Bedrock goldens of task 3.4
    - **Property 14: Variant tables match OpenCode** (as a table-driven golden test)
    - **Validates: Requirements 4.5, 4.6, 4.9, 4.11, 4.14, 4.15, 9.4, 12.1, 12.2, 12.3**

  - [x]* 13.4 Add the manual smoke test script
    - `scripts/smoke-model-layer.sh` that runs a short tool-using prompt when API keys are set and prints whether a reasoning-off notice, text between tool calls and "Finished: tool_calls" rows appear. Skips cleanly without keys
    - _Requirements: 12.7_

- [x] 14. Final checks
  - [x] 14.1 Run build, vet and tests for all touched packages
    - `go build ./...`, `go vet` and `go test` for `internal/core/catalog`, `internal/core/provider/...`, `internal/core/agent`, `internal/core/httpapi`, `cmd/bellu`, `tools/...`
    - Web: `vitest --run` for `web/packages/app` (rows and composer tests)
    - Confirm `internal/core/agent/prompts/build.txt` is unchanged
    - _Requirements: 11.2, 11.3, 12.4, 12.5, 12.6_

- [x] 15. Final checkpoint - Ensure all tests pass
  - Ensure all tests pass, ask the user if questions arise.

## Notes

- Tasks marked with `*` are optional and can be skipped for faster MVP
- Each task references specific requirements for traceability
- Task 7.1 seeds `packages_gen.go` by hand. Task 13.1 replaces it with generated output
- The design clamps an effort that the model list lacks instead of rejecting it. Requirement 5.7 is covered by string-level validation plus clamping
- Property tests validate universal correctness properties. Unit, example and golden tests validate specific cases

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1", "4.1", "6.1", "11.1", "13.2"] },
    { "id": 1, "tasks": ["1.2", "2.1", "4.2", "4.3", "6.2", "11.2"] },
    { "id": 2, "tasks": ["2.2", "3.3", "6.3", "7.1", "7.3"] },
    { "id": 3, "tasks": ["2.3", "2.4", "2.5", "7.2", "13.1"] },
    { "id": 4, "tasks": ["2.6", "3.1", "3.2", "7.4", "10.1", "10.2", "10.3", "11.3", "11.4"] },
    { "id": 5, "tasks": ["3.4", "7.5", "7.6", "8.1", "9.1", "10.4", "13.3"] },
    { "id": 6, "tasks": ["8.2", "9.2", "9.3", "10.5", "10.6", "10.7", "12.1", "13.4"] },
    { "id": 7, "tasks": ["8.3"] },
    { "id": 8, "tasks": ["8.4"] },
    { "id": 9, "tasks": ["14.1"] }
  ]
}
```
