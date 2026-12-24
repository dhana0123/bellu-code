# Requirements Document

## Introduction

The adaptive-model-layer spec ported OpenCode's model and provider layer to Bellu. The parity audit in `docs/opencode-parity.md` lists the gaps that remain. This spec closes every one of them, for the providers Bellu already supports through built-in adapters, and adds a live differential harness that runs the same prompt through OpenCode and through Bellu against real providers and compares the requests and the behavior.

The Go backend is under `internal/core`. The web app is under `web/packages/app`. The reference implementation is the OpenCode checkout at `/home/ubuntu/opencode-ref/packages`. The agent loop structure, the session store, the HTTP API shape (additive changes only) and the reasoning-off fallback stay as they are.

Out of scope: providers that need a custom SDK (Cohere native, Vertex, gateways, SAP, GitLab, Venice, watsonx), and the audit of tools, permissions, session storage and the server.

## Glossary

- **Bellu**: the Go backend and the `bellu` binary, including `bellu serve`.
- **OpenCode**: the reference checkout at `/home/ubuntu/opencode-ref`.
- **Catalog**: the Bellu model catalog in `internal/core/catalog`, loaded from models.dev.
- **Catalog_Cache**: the on-disk copy of the models.dev document in the Bellu data directory, with its validators (ETag and digest).
- **Cost_Tier**: a price override of a model that applies above a token threshold (`context_over_200k` or a `tiers` entry).
- **Pricing**: the code that turns usage into a cost for a session (`internal/core/session/cost.go`).
- **Prompt_Layer**: the code that selects and combines the system prompt of an agent for a model (`internal/core/agent/context.go`, `promptfor.go`).
- **Prompt_Mode**: one of `override` (replace the prompt), `append` (add after the prompt) or `after-first-line` (insert after the first line of the prompt).
- **Family_Prompt**: an embedded prompt file for one model family: anthropic, gpt, gpt-6.2, gpt-astra, gpt-astra-6.3, kimi, meta, meta-ember, trinity.
- **Build_Prompt**: the embedded prompt file `internal/core/agent/prompts/build.txt` of the build agent.
- **Provider_Error_Classifier**: the code in `internal/core/provider/errors.go` that gives a provider error its kind.
- **Effort_Update**: a per-turn message that changes the reasoning effort of a conversation without changing the system prompt.
- **Tool_Result_Image**: an image attached to the result of a tool call.
- **Adapter**: a provider package under `internal/core/provider` that turns a `provider.Request` into an HTTP call and a stream of events.
- **Responses_API**: the OpenAI `/responses` wire protocol.
- **Quota_Error**: a provider error that says the account has no budget or credit left, which does not clear by waiting.
- **Rate_Limit_Error**: a provider error that says too many requests were made, which clears by waiting.
- **Runner**: the agent loop in `internal/core/agent` (`runner.go`, `turn.go`).
- **Empty_Response**: a model response with no text, no reasoning and no tool call.
- **Media_Limit_Error**: a provider error that says a request has too many images or media, or media that are too large.
- **Final_Step**: the last model call a turn is allowed to make, in which tools are not offered.
- **Precompute**: a background summary of the history that is prepared before compaction is due.
- **Thought_Block**: the timeline component `web/packages/app/src/session/tools/thought-block.tsx`.
- **Live_Parity_Harness**: the tool under `tools/liveparity` and its helper script under `tools/liveparity/oracle`.
- **Oracle**: OpenCode run non-interactively from `/home/ubuntu/opencode-ref`.
- **Recording_Proxy**: a local reverse proxy that forwards to the real provider and records requests and responses.
- **Recorded_Exchange**: one request and its streamed response as captured by the Recording_Proxy, with secrets redacted.
- **Parity_Check_Case**: one provider and model pair that the Live_Parity_Harness runs through both sides.
- **Mismatch**: a difference between the Oracle and Bellu in a reasoning or limit field, or a provider rejection that only one side receives.

## Requirements

### Requirement 1

**User Story:** As a user, I want the model catalog to survive restarts and offline starts, so that model lists and prices do not depend on a network call at every start.

#### Acceptance Criteria

1. WHEN the Catalog refreshes and models.dev answers with a new document, THE Catalog SHALL write the document and its validators to the Catalog_Cache in the Bellu data directory.
2. WHEN the Catalog refreshes and a Catalog_Cache exists, THE Catalog SHALL send the stored ETag in an `If-None-Match` header.
3. WHEN models.dev answers 304 Not Modified, THE Catalog SHALL keep the cached document and update the cache timestamp.
4. WHEN the Catalog starts, THE Catalog SHALL load the Catalog_Cache before the first network refresh.
5. IF the Catalog_Cache is missing, unreadable or fails its digest check, THEN THE Catalog SHALL use the bundled snapshot.
6. IF a refresh fails, THEN THE Catalog SHALL keep the document it already has and record the error.
7. THE Catalog SHALL write the Catalog_Cache by writing a temporary file and renaming it, so that a partial file is never read.

### Requirement 2

**User Story:** As a user, I want session costs to use the price tier of the request size, so that long-context requests are priced correctly.

#### Acceptance Criteria

1. WHEN the Catalog parses a models.dev model with a `context_over_200k` cost or a `tiers` list, THE Catalog SHALL store each Cost_Tier with its threshold and prices.
2. WHEN Pricing computes the cost of a request whose input tokens exceed the threshold of a Cost_Tier, THE Pricing SHALL use the prices of the highest Cost_Tier whose threshold is exceeded.
3. WHEN Pricing computes the cost of a request whose input tokens do not exceed any threshold, THE Pricing SHALL use the base prices of the model.
4. WHERE a Cost_Tier omits a price field, THE Pricing SHALL use the base price for that field.
5. THE Catalog SHALL expose the Cost_Tiers of a model through the existing model JSON as additive fields.

### Requirement 3

**User Story:** As a user, I want the Prompt_Layer to give each model family the instructions that suit it, so that models behave as in OpenCode.

#### Acceptance Criteria

1. THE Prompt_Layer SHALL embed one Family_Prompt file for each of anthropic, gpt, gpt-6.2, gpt-astra, gpt-astra-6.3, kimi, meta, meta-ember and trinity, with the text of the OpenCode files.
2. WHEN a model id contains `gpt-astra-latest`, THE Prompt_Layer SHALL select the gpt-astra-6.3 Family_Prompt.
3. WHEN a model id contains one of `gpt-6.2`, `gpt-6-2`, `gpt-62`, `gpt-latest`, `gpt-sol-latest` or `gpt-terra-latest`, THE Prompt_Layer SHALL select the gpt-6.2 Family_Prompt.
4. WHEN a model id contains `gpt` and `astra`, THE Prompt_Layer SHALL select the gpt-astra-6.3 Family_Prompt for version 6.3 and later and the gpt-astra Family_Prompt for earlier versions.
5. WHEN a model id contains `gpt` and no other rule applies, THE Prompt_Layer SHALL select the gpt Family_Prompt in `override` mode.
6. WHEN a model id contains `claude`, THE Prompt_Layer SHALL select the anthropic Family_Prompt in `append` mode.
7. WHEN a model id contains `trinity`, THE Prompt_Layer SHALL select the trinity Family_Prompt in `override` mode.
8. WHEN a model id contains `muse-ember`, THE Prompt_Layer SHALL select the meta-ember Family_Prompt in `after-first-line` mode, and WHEN it contains `muse`, THE Prompt_Layer SHALL select the meta Family_Prompt in `append` mode.
9. WHEN a catalog family starts with `kimi`, or a model without a catalog family has `kimi` in its id or name, THE Prompt_Layer SHALL select the kimi Family_Prompt in `append` mode.
10. WHEN the Prompt_Layer applies a Family_Prompt in `override` mode, THE Prompt_Layer SHALL replace the agent prompt, in `append` mode add the Family_Prompt after the agent prompt, and in `after-first-line` mode insert the Family_Prompt after the first line of the agent prompt.
11. WHILE an agent sets a prompt in the configuration, THE Prompt_Layer SHALL send that prompt unchanged.
12. THE Prompt_Layer SHALL keep the Secure Build security section and the existing agents in the prompts it sends.

### Requirement 4

**User Story:** As a user, I want the build prompt to match OpenCode's guidance on narration and shell use, so that output stays clean.

#### Acceptance Criteria

1. THE Build_Prompt SHALL omit the line that starts with "Narrate as you work" from `internal/core/agent/prompts/build.txt`.
2. WHERE the shell tool is offered, THE Prompt_Layer SHALL include the guidance not to chain shell commands with separators such as `echo "===="` or `printf '---'`.
3. THE Build_Prompt SHALL keep every other line of `build.txt` as it is.

### Requirement 5

**User Story:** As a user, I want a turn to continue when the model returns nothing, so that the work does not stop silently.

#### Acceptance Criteria

1. WHEN a model response is an Empty_Response and the finish reason is not a stop caused by the user, THE Runner SHALL add the OpenCode continuation message to the conversation and call the model again.
2. IF three consecutive model responses in one turn are Empty_Responses, THEN THE Runner SHALL end the turn with a failed state and an error message that names the empty responses.
3. WHEN a model response that is not an Empty_Response follows an Empty_Response, THE Runner SHALL reset the empty-response count to zero.

### Requirement 6

**User Story:** As a user, I want tool results that contain images to reach the model, so that the model can see screenshots and other images that tools return.

#### Acceptance Criteria

1. WHEN a tool result contains an image, THE Runner SHALL keep the image with the tool result in the request it builds for the next model call.
2. WHEN the Anthropic Adapter receives a Tool_Result_Image, THE Anthropic Adapter SHALL send the image as an image block in the content of the `tool_result` block.
3. WHEN the Bedrock Adapter receives a Tool_Result_Image, THE Bedrock Adapter SHALL send the image as an image block in the content of the `toolResult`.
4. WHEN the Responses_API Adapter receives a Tool_Result_Image, THE Responses_API Adapter SHALL send the image as an `input_image` item in the `function_call_output` output.
5. WHEN the Gemini Adapter receives a Tool_Result_Image, THE Gemini Adapter SHALL send the image as an `inlineData` part next to the `functionResponse`.
6. WHEN the OpenAI-compatible chat Adapter receives a Tool_Result_Image, THE OpenAI-compatible chat Adapter SHALL send the tool message with its text and then a user message that carries the image, as OpenCode `lowerToolMessages` does.
7. WHERE the model does not accept image input, THE Runner SHALL replace the Tool_Result_Image with a text note that names the omitted image.
8. WHEN a tool result has no image, THE Adapter SHALL send the same request body as before this change.

### Requirement 7

**User Story:** As a user, I want Azure, xAI and Copilot to use the Responses_API where OpenCode uses it, so that those models get the same features and reasoning handling.

#### Acceptance Criteria

1. WHEN the Azure Adapter serves a model that OpenCode routes to the Responses_API, THE Azure Adapter SHALL send the request to the Azure `/responses` path.
2. WHEN the xAI Adapter serves a model that OpenCode routes to the Responses_API, THE xAI Adapter SHALL send the request to `/responses`.
3. WHEN the Copilot Adapter serves a model that OpenCode routes to the Responses_API, THE Copilot Adapter SHALL send the request to `/responses`.
4. WHEN an Adapter serves a model that OpenCode routes to chat, THE Adapter SHALL send the request to `/chat/completions`.
5. THE route function SHALL return the same wire protocol as the OpenCode route for each tested provider and model id.

### Requirement 8

**User Story:** As a user, I want per-turn effort changes to reach models that support them, so that a changed effort applies to the next turn without a new conversation.

#### Acceptance Criteria

1. WHEN the effort of a turn differs from the effort of the previous turn and the model is Claude Opus 5 or later, or Claude 5.1 or later, THE Anthropic Adapter SHALL send an Effort_Update as a system message with the `output_config` effort of the new turn.
2. WHEN the effort of a turn differs from the effort of the previous turn and the model is GPT-6 or later on the Responses_API, THE Responses_API Adapter SHALL send an Effort_Update with the new reasoning effort.
3. WHEN the effort of a turn equals the effort of the previous turn, THE Adapter SHALL send no Effort_Update.
4. WHERE the model does not support Effort_Updates, THE Adapter SHALL send the effort in the request fields as it does before this change.
5. THE Adapter SHALL send the same Effort_Update for the same pair of previous and new effort values.

### Requirement 9

**User Story:** As a user, I want Google cache reads counted in usage, so that token and cost numbers match what the provider billed.

#### Acceptance Criteria

1. WHEN a Gemini response reports `cachedContentTokenCount`, THE Gemini Adapter SHALL report that count as cache-read tokens in the usage.
2. WHEN a Gemini response reports `cachedContentTokenCount`, THE Gemini Adapter SHALL report the input tokens as `promptTokenCount` minus `cachedContentTokenCount`.
3. WHEN a Gemini response omits `cachedContentTokenCount`, THE Gemini Adapter SHALL report zero cache-read tokens and the input tokens as `promptTokenCount`.

### Requirement 10

**User Story:** As a user, I want Bedrock cache points only where the model allows them, so that Bedrock does not reject requests.

#### Acceptance Criteria

1. WHEN a Bedrock model is eligible for a cache time-to-live under the OpenCode `bedrock-cache.ts` rules, THE Bedrock Adapter SHALL send the time-to-live in the cache point.
2. WHEN a Bedrock model is not eligible for a cache time-to-live, THE Bedrock Adapter SHALL send the cache point without a time-to-live.
3. WHEN a Bedrock model does not support cache points, THE Bedrock Adapter SHALL send no cache point.

### Requirement 11

**User Story:** As a user, I want out-of-budget errors to stop a turn at once, so that Bellu does not retry an error that waiting cannot fix.

#### Acceptance Criteria

1. WHEN a provider returns an error that matches the OpenCode quota rules, THE Provider_Error_Classifier SHALL classify the error as a Quota_Error.
2. WHEN a provider returns an error that matches the OpenCode rate-limit rules and no quota rule, THE Provider_Error_Classifier SHALL classify the error as a Rate_Limit_Error.
3. WHEN an error is a Rate_Limit_Error, THE Runner SHALL retry the call with the backoff it uses today.
4. IF an error is a Quota_Error, THEN THE Runner SHALL end the call without a retry and show the provider message to the user.
5. THE Provider_Error_Classifier SHALL give the same class to the same status code and body.

### Requirement 12

**User Story:** As a user, I want requests to identify Bellu to providers, so that OpenRouter attribution works and providers see a client name.

#### Acceptance Criteria

1. WHEN the OpenRouter Adapter sends a request, THE OpenRouter Adapter SHALL send the headers `HTTP-Referer`, `X-Title` and `User-Agent`.
2. WHEN any other Adapter sends a request and OpenCode sends a `User-Agent` for that provider, THE Adapter SHALL send a `User-Agent` that names Bellu and its version.
3. WHERE the configuration sets a header for a provider, THE Adapter SHALL send the configured value instead of the default value.
4. THE Adapter SHALL record no header value in logs that comes from a credential.

### Requirement 13

**User Story:** As a user, I want a request that the provider rejects for too many or too large images to recover, so that a long visual session does not end with an error.

#### Acceptance Criteria

1. WHEN a provider returns a Media_Limit_Error, THE Runner SHALL remove or shrink images in the request history, oldest first, and call the model again.
2. IF a turn has used four media recoveries, THEN THE Runner SHALL end the call with the Media_Limit_Error.
3. WHEN the Runner removes an image, THE Runner SHALL replace it with a text note that names the removed image.
4. THE Runner SHALL leave the stored session messages unchanged by a media recovery.

### Requirement 14

**User Story:** As a user, I want the final step of a turn to keep reasoning where the provider allows it, so that the last answer uses the same thinking as earlier steps.

#### Acceptance Criteria

1. WHEN the Runner builds the Final_Step request for a provider that accepts reasoning with a final assistant message, THE Runner SHALL keep the reasoning setting of the turn.
2. WHERE the provider rejects an assistant-prefill message together with thinking, THE Runner SHALL build the Final_Step request in the way OpenCode does for that provider.
3. WHERE the provider needs reasoning off for the Final_Step, THE Runner SHALL turn reasoning off for that call only.

### Requirement 15

**User Story:** As a user, I want compaction summaries ready before I hit the context limit, so that compaction does not make me wait.

#### Acceptance Criteria

1. WHILE a session is idle and its context size is within the Precompute lead of the compaction ceiling, THE Runner SHALL start a Precompute in the background.
2. WHEN a Precompute is ready and an automatic compaction becomes due, THE Runner SHALL use the Precompute when it still matches the history.
3. IF a new prompt arrives while a Precompute runs, THEN THE Runner SHALL cancel the Precompute.
4. IF a Precompute fails, THEN THE Runner SHALL record the error and leave the session usable.

### Requirement 16

**User Story:** As a user, I want the thinking heading in the timeline to show a topic, so that I can tell reasoning blocks apart.

#### Acceptance Criteria

1. WHEN reasoning text starts with a bold heading, THE Thought_Block SHALL show the heading as "Thinking - <topic>".
2. WHEN reasoning text has no bold heading, THE Thought_Block SHALL show "Thinking".
3. WHILE reasoning is streaming and the heading is not complete, THE Thought_Block SHALL show "Thinking".
4. THE Thought_Block SHALL limit the topic to one line.

### Requirement 17

**User Story:** As a maintainer, I want to compare Bellu with OpenCode on real providers, so that I find parity differences that mock tests cannot show.

#### Acceptance Criteria

1. WHEN the Live_Parity_Harness runs a Parity_Check_Case, THE Live_Parity_Harness SHALL send the same prompt and the same model through the Oracle and through `bellu serve`.
2. THE Live_Parity_Harness SHALL point both sides at the Recording_Proxy, and THE Recording_Proxy SHALL forward each request to the real provider.
3. WHEN the Recording_Proxy handles a request, THE Recording_Proxy SHALL record the method, path, body, headers and streamed response as a Recorded_Exchange with secrets redacted.
4. THE Live_Parity_Harness SHALL compare the Recorded_Exchanges of both sides on the thinking, `output_config`, reasoning, `thinkingConfig` and `reasoning_effort` fields, the max-token field, the tool schema shape, the tool call ids and the replayed reasoning.
5. THE Live_Parity_Harness SHALL compare the observed behavior of both sides on acceptance or rejection, use of the reasoning-off fallback, text between tool calls, the tool calls made and the finish reasons.
6. THE Live_Parity_Harness SHALL print a table of differences per Parity_Check_Case.
7. IF the table contains a Mismatch, THEN THE Live_Parity_Harness SHALL exit with a non-zero code.
8. WHEN a provider API key environment variable is not set, THE Live_Parity_Harness SHALL skip the Parity_Check_Cases of that provider and list them as skipped.
9. THE Live_Parity_Harness SHALL read keys from `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `DEEPSEEK_API_KEY`, `GROQ_API_KEY` and `OPENROUTER_API_KEY`, and SHALL print no key value in any output.
10. WHERE the user sets no case list, THE Live_Parity_Harness SHALL run the default cases: Anthropic claude-sonnet-4-6 and claude-sonnet-4-5, OpenAI gpt-5, Google gemini-2.5-flash and gemini-3-pro-preview, DeepSeek deepseek-reasoner, one Groq reasoning model, and one OpenRouter Claude model.
11. WHEN no key is set for any case, THE Live_Parity_Harness SHALL exit with code zero and report "skipped: no keys".
12. WHEN the same inputs are compared twice, THE Live_Parity_Harness SHALL produce the same differences.
