# Requirements Document

## Introduction

Bellu Code differs from OpenCode in how it reads the models.dev catalog, routes providers, maps reasoning options, shapes requests and renders step finishes. These differences are recorded in `docs/opencode-parity.md`. This feature closes the gaps listed in that audit's phases A to E and the timeline fix. It covers catalog metadata, provider routing by SDK package, a reasoning resolver ported from OpenCode `variant.ts`, per-model effort lists, output token limits, OpenAI-compatible request shaping, a Gemini schema normalizer and the hidden `tool_calls` finish row.

The existing agent loop, session store, HTTP server and reasoning-off fallback stay in place. The Secure Build prompt (`internal/core/agent/prompts/build.txt`), model-family prompt variants, the later engine audit and the cosmetic items of audit gap 12 are out of scope.

## Glossary

- **Catalog**: The Go component in `internal/core/catalog` that loads and serves the models.dev data.
- **Catalog_Provider**: A provider entry in the models.dev catalog, identified by provider id.
- **Catalog_Model**: A model entry in the models.dev catalog under a Catalog_Provider.
- **SDK_Package**: The `npm` value that names the AI SDK package of a Catalog_Provider or Catalog_Model, for example `@ai-sdk/openai-compatible`.
- **Protocol_Registry**: The component that maps an SDK_Package to a provider adapter.
- **Adapter**: A Go provider implementation. The native Adapters are anthropic, openai (Responses), google, bedrock. The openaicompat Adapter serves Chat Completions APIs.
- **Resolver**: The component in `internal/core/provider` that determines whether a Catalog_Model is usable and which Adapter serves the Catalog_Model.
- **Reasoning_Resolver**: The Go component that converts protocol, provider id, model id, reasoning_options and a selected effort into request options. It is a port of OpenCode `core/src/variant.ts`.
- **Reasoning_Options**: The catalog `reasoning_options` field of a Catalog_Model. It lists a toggle, the effort values and the budget minimum and maximum.
- **Effort**: The `provider.Effort` value. The values are `off`, `low`, `medium`, `high`, `none`, `minimal`, `xhigh`, `max`.
- **Effort_List**: The ordered list of Effort values that a Catalog_Model accepts.
- **Composer**: The web prompt composer in `web/packages/app/src/session/composer.tsx`.
- **Interleaved_Field**: The catalog `interleaved` field of a Catalog_Model. It names the response field that carries reasoning text to echo back in later requests.
- **Provider_Override**: The model level `provider` object with `npm`, `api` and `shape` that replaces the provider level values for one Catalog_Model.
- **Credential_Fallback**: The use of the Catalog_Provider `env` variable names to find an API key when no configured key exists.
- **Custom_Provider**: A provider declared in the Bellu configuration under `providers.<id>` with an `endpoint` value.
- **Output_Limit**: The maximum output token count that the System computes for a request.
- **Max_Tokens_Field**: The catalog value that names the request field carrying the output token limit, for example `max_tokens` or `max_completion_tokens`.
- **Reasoning_Replay**: The act of sending the reasoning content of earlier assistant messages back to the model in later requests.
- **Tool_Call_Id_Rewriter**: The openaicompat component that rewrites tool call ids to the format the target model requires.
- **Schema_Normalizer**: The Google Adapter component that converts a tool JSON schema into a schema the Generate Content API accepts.
- **Timeline**: The web session timeline built by `web/packages/app/src/session/logic/rows.ts`.
- **Finish_Part**: A session part of type `finish` that records the reason a model step ended.
- **Tool_Group**: A collapsed group of consecutive tool rows in the Timeline.
- **Reasoning_Fallback**: The existing behavior in `internal/core/agent/reasoning.go` and `turn.go` that repeats a step without reasoning when the provider rejects reasoning.
- **Golden_Test**: A Go test that compares a generated request body with a stored expected body.
- **System**: The Bellu Code backend and web application taken together.

## Requirements

### Requirement 1: Read extended catalog metadata

**User Story:** As a developer, I want the Catalog to keep the SDK package, endpoint, credential and reasoning metadata of each model, so that routing and reasoning decisions use catalog data instead of hard-coded lists.

#### Acceptance Criteria

1. WHEN the Catalog parses a Catalog_Provider, THE Catalog SHALL store the `npm`, `api` and `env` values of the Catalog_Provider.
2. WHEN the Catalog parses a Catalog_Model, THE Catalog SHALL store the `reasoning_options`, `interleaved`, `family` and `status` values of the Catalog_Model.
3. WHEN a Catalog_Model contains a Provider_Override, THE Catalog SHALL store the `npm`, `api` and `shape` values of the Provider_Override on the Catalog_Model.
4. WHEN a Catalog_Model has a Provider_Override value, THE Catalog SHALL report that value as the effective value for that Catalog_Model in place of the Catalog_Provider value.
5. WHEN a Catalog_Model has `status` equal to `deprecated`, THE Catalog SHALL exclude the Catalog_Model from the list of selectable models.
6. WHEN a Catalog_Model has `status` equal to `alpha` or `beta`, THE Catalog SHALL keep the Catalog_Model in the list of selectable models.
7. IF a catalog field is absent from the models.dev data, THEN THE Catalog SHALL store the zero value for that field and continue parsing the remaining entries.
8. THE Catalog SHALL parse the bundled `catalog/models.json` snapshot and a live models.dev payload with the same parser.

### Requirement 2: Route catalog providers by SDK package

**User Story:** As a user, I want every catalog provider that uses a supported SDK package to be usable, so that I can select models from providers such as groq, deepseek, mistral, togetherai and fireworks.

#### Acceptance Criteria

1. THE Protocol_Registry SHALL map `@ai-sdk/anthropic` to the anthropic Adapter.
2. THE Protocol_Registry SHALL map `@ai-sdk/openai` to the openai Responses Adapter.
3. THE Protocol_Registry SHALL map `@ai-sdk/google` to the google Adapter.
4. THE Protocol_Registry SHALL map `@ai-sdk/amazon-bedrock` to the bedrock Adapter.
5. THE Protocol_Registry SHALL map `@ai-sdk/openai-compatible` and each other chat-completions SDK_Package listed in the design to the openaicompat Adapter.
6. WHEN the Resolver resolves a Catalog_Model whose effective SDK_Package is in the Protocol_Registry, THE Resolver SHALL report the Catalog_Model as usable once a credential exists for the Catalog_Provider.
7. WHEN the openaicompat Adapter serves a Catalog_Model, THE openaicompat Adapter SHALL send requests to the effective `api` base URL of the Catalog_Model.
8. IF the effective SDK_Package of a Catalog_Model is absent from the Protocol_Registry, THEN THE Resolver SHALL report the Catalog_Model as not usable.
9. THE Resolver SHALL keep the existing dedicated Adapters for openrouter, bellu, xai, azure, github-copilot and local providers.
10. WHERE a Custom_Provider declares `providers.<id>.endpoint`, THE Resolver SHALL serve the Custom_Provider through the openaicompat Adapter at that endpoint.
11. WHERE a Custom_Provider declares model ids, THE Catalog SHALL list those model ids under the Custom_Provider id.
12. THE Protocol_Registry SHALL leave providers that require a custom SDK, including watsonx, SAP, GitLab and Venice, as not usable.

### Requirement 3: Use catalog environment names for credentials

**User Story:** As a user, I want Bellu Code to find my API key through the environment variable names that models.dev lists, so that I do not need to configure each provider by hand.

#### Acceptance Criteria

1. WHEN no key is configured for a Catalog_Provider in the Bellu configuration, THE Resolver SHALL read each variable named in the `env` list of the Catalog_Provider in list order.
2. WHEN a variable named in the `env` list holds a non-empty value, THE Resolver SHALL use that value as the credential for the Catalog_Provider.
3. WHEN a key is configured for a Catalog_Provider in the Bellu configuration, THE Resolver SHALL use the configured key in place of the Credential_Fallback.
4. IF no configured key and no non-empty `env` variable exists for a Catalog_Provider, THEN THE Resolver SHALL report the Catalog_Provider as not usable.
5. THE System SHALL omit credential values from logs and from API responses that describe provider status.

### Requirement 4: Resolve reasoning options per protocol and model

**User Story:** As a user, I want each model to receive the reasoning request format it accepts, so that reasoning works on the first request and the Reasoning_Fallback does not run.

#### Acceptance Criteria

1. THE Reasoning_Resolver SHALL accept a protocol, a provider id, a model id, the Reasoning_Options and an Effort, and SHALL return the request options for that combination.
2. WHEN the protocol is Anthropic Messages and the model is Claude 4.6 or a later Claude version, THE Reasoning_Resolver SHALL return `thinking` with `type` equal to `adaptive` and `display` equal to `summarized`, and SHALL return `output_config.effort` set to the selected Effort.
3. WHEN the protocol is Anthropic Messages and the model is Claude 3.7 or Claude 4.0 to 4.5 other than Opus 4.5, THE Reasoning_Resolver SHALL return `thinking` with `type` equal to `enabled` and a `budget_tokens` value derived from the Effort and the model limits, with a ceiling of 32000 tokens.
4. WHEN the protocol is Anthropic Messages and the model is Claude Opus 4.5, THE Reasoning_Resolver SHALL return `thinking` with `type` equal to `enabled`, a `budget_tokens` value of 16000, and `output_config.effort` set to the selected Effort.
5. WHEN the protocol is Anthropic Messages and the Effort is `none` and the model can disable thinking, THE Reasoning_Resolver SHALL return `thinking` with `type` equal to `disabled`.
6. WHEN the protocol is Anthropic Messages and the Effort is `none` and the model always thinks, THE Reasoning_Resolver SHALL return no `thinking` option.
7. WHEN the protocol is Bedrock Converse and the model is Claude 4.6 or a later Claude version, THE Reasoning_Resolver SHALL return `additionalModelRequestFields` with `thinking` of `type` `adaptive` and `output_config.effort` set to the selected Effort.
8. WHEN the protocol is Bedrock Converse and the model is Claude 3.7 or Claude 4.0 to 4.5, THE Reasoning_Resolver SHALL return `additionalModelRequestFields` with `thinking` of `type` `enabled` and a `budget_tokens` value.
9. WHEN the protocol is Bedrock Converse and the model belongs to the Nova 2, gpt-oss, `openai.*` or `xai.*` families, THE Reasoning_Resolver SHALL return the reasoning fields that OpenCode `variant.ts` returns for that family.
10. WHEN the protocol is Gemini Generate Content and the Reasoning_Options list effort values, THE Reasoning_Resolver SHALL return `thinkingConfig` with `includeThoughts` equal to true and `thinkingLevel` set to the selected Effort.
11. WHEN the protocol is Gemini Generate Content and the Reasoning_Options define a toggle, THE Reasoning_Resolver SHALL return `thinkingBudget` equal to 0 for the Effort `off` and `thinkingBudget` equal to -1 for any active Effort.
12. WHEN the protocol is OpenAI Responses, THE Reasoning_Resolver SHALL return `reasoning.effort` set to the selected Effort, including the values `none`, `minimal` and `xhigh`, together with `reasoning.summary` equal to `auto` and the encrypted reasoning content include.
13. WHEN the protocol is OpenAI Chat Completions or Mistral chat, THE Reasoning_Resolver SHALL return `reasoning_effort` set to the selected Effort.
14. WHEN the provider is openrouter, THE Reasoning_Resolver SHALL return a `reasoning` object containing `effort`, `enabled` or `max_tokens` according to the Reasoning_Options of the model.
15. WHEN the provider is deepseek, moonshot, Z.ai, alibaba, minimax or cohere, THE Reasoning_Resolver SHALL return the dialect fields that OpenCode `variant.ts` returns for that provider.
16. WHEN no provider specific rule matches an openaicompat request, THE Reasoning_Resolver SHALL return `reasoning_effort` set to the selected Effort.
17. IF the Reasoning_Options of a Catalog_Model are absent and the Catalog_Model has `reasoning` equal to true, THEN THE Reasoning_Resolver SHALL use the protocol default Effort_List of OpenCode `variant.ts`.
18. IF the Catalog_Model has `reasoning` equal to false, THEN THE Reasoning_Resolver SHALL return no reasoning options.
19. THE Reasoning_Resolver SHALL replace the per-provider mapping functions in `internal/core/provider/reasoning/reasoning.go`.

### Requirement 5: Expose per-model effort lists

**User Story:** As a user, I want the Composer to offer only the effort levels that the selected model supports, so that I cannot select a level the model rejects.

#### Acceptance Criteria

1. THE provider package SHALL define the Effort values `none`, `minimal`, `xhigh` and `max` in addition to `off`, `low`, `medium` and `high`.
2. WHEN a client requests the models of a provider, THE System SHALL include the Effort_List of each Catalog_Model in the response.
3. THE Reasoning_Resolver SHALL derive the Effort_List of a Catalog_Model from the Reasoning_Options and the protocol defaults of OpenCode `variant.ts`.
4. WHEN the user selects a model in the Composer, THE Composer SHALL display exactly the Effort values in the Effort_List of that model.
5. WHEN the user selects a model whose Effort_List excludes the current Effort, THE Composer SHALL set the Effort to the default value of the new Effort_List.
6. WHEN the user selects a model without reasoning support, THE Composer SHALL hide the effort control.
7. IF a prompt request carries an Effort that the target model's Effort_List excludes, THEN THE System SHALL reject the request with a validation error that names the accepted values.
8. WHEN the selected Effort is `off` and the Reasoning_Options define a way to disable reasoning, THE Reasoning_Resolver SHALL return the request options that disable reasoning for that model.

### Requirement 6: Set output token limits from the catalog

**User Story:** As a user, I want each request to carry an output token limit that fits the model and the remaining context, so that models with small limits are not rejected and long answers are not cut short by server defaults.

#### Acceptance Criteria

1. WHEN the System builds a request for a main agent turn, THE System SHALL set `MaxOut` to the Output_Limit.
2. THE System SHALL compute the Output_Limit as the catalog `limit.output` of the model, or 32000 when the catalog value is absent or zero.
3. THE System SHALL cap the Output_Limit at 256000 tokens.
4. WHEN the remaining context window after the prompt is smaller than the Output_Limit, THE System SHALL reduce the Output_Limit to the remaining context window.
5. WHEN the remaining context window is smaller than 1024 tokens, THE System SHALL set the Output_Limit to 1024 tokens or to the catalog output limit when that is lower.
6. WHEN a Catalog_Model declares a Max_Tokens_Field, THE openaicompat Adapter SHALL write the Output_Limit into that request field.
7. WHEN a Catalog_Model declares no Max_Tokens_Field, THE openaicompat Adapter SHALL write the Output_Limit into `max_tokens`.
8. WHEN the Anthropic Adapter receives an Output_Limit, THE Anthropic Adapter SHALL use that value in place of the fixed 32000 fallback and SHALL fit the thinking budget against that value.
9. WHEN the openai, google and bedrock Adapters receive an Output_Limit, THE Adapters SHALL send the Output_Limit in the request field defined by their protocol.
10. THE System SHALL keep the existing `MaxOut` values used for titles, compaction and summaries.

### Requirement 7: Replay reasoning on OpenAI-compatible APIs

**User Story:** As a user, I want reasoning content echoed back to models that need it, so that tool loops with DeepSeek, Kimi, GLM and OpenRouter models do not fail or lose reasoning.

#### Acceptance Criteria

1. WHEN the openaicompat Adapter parses a streamed response, THE openaicompat Adapter SHALL read reasoning text from `reasoning_content`, `reasoning`, `reasoning_text` and `reasoning_details`.
2. WHEN the openaicompat Adapter builds a request that contains an earlier assistant message with reasoning, THE openaicompat Adapter SHALL write that reasoning into the request field named by the Interleaved_Field of the Catalog_Model.
3. WHERE the Catalog_Model declares no Interleaved_Field, THE openaicompat Adapter SHALL omit reasoning from earlier assistant messages.
4. WHEN the provider is openrouter and a response contains `reasoning_details`, THE openaicompat Adapter SHALL store the `reasoning_details` entries and send them back unchanged in later requests.
5. WHEN the Reasoning_Fallback has turned reasoning off for the current turn, THE openaicompat Adapter SHALL omit Reasoning_Replay for that turn.

### Requirement 8: Rewrite tool call ids and apply Mistral message rules

**User Story:** As a user, I want tool loops to work on models with strict tool call id formats, so that Mistral and Claude-via-compat models accept the conversation history.

#### Acceptance Criteria

1. WHEN the openaicompat Adapter serves a Mistral model, THE Tool_Call_Id_Rewriter SHALL rewrite each tool call id to a string of exactly 9 alphanumeric characters.
2. WHEN the openaicompat Adapter serves an OpenAI model, THE Tool_Call_Id_Rewriter SHALL rewrite each tool call id longer than 40 characters to a string of at most 40 characters.
3. WHEN the openaicompat Adapter serves a Claude model, THE Tool_Call_Id_Rewriter SHALL rewrite each tool call id to characters in the set `a-z`, `A-Z`, `0-9`, `_` and `-`.
4. THE Tool_Call_Id_Rewriter SHALL map the same original id to the same rewritten id in the assistant tool call and in the matching tool result.
5. THE Tool_Call_Id_Rewriter SHALL map different original ids within one request to different rewritten ids.
6. WHEN the openaicompat Adapter serves a Mistral model and a tool result message is followed by a user message, THE openaicompat Adapter SHALL insert an assistant message between the tool result and the user message.
7. WHEN the openaicompat Adapter serves a Mistral model, THE openaicompat Adapter SHALL merge consecutive user messages into one user message.

### Requirement 9: Normalize tool schemas for Gemini

**User Story:** As a user, I want MCP and built-in tools with unusual JSON schemas to work on Gemini models, so that requests are not rejected with HTTP 400.

#### Acceptance Criteria

1. WHEN the Google Adapter sends a tool schema, THE Schema_Normalizer SHALL remove each `required` entry that has no matching property.
2. WHEN a tool schema contains a tuple form of `items`, THE Schema_Normalizer SHALL convert the tuple form into a single `items` schema that Generate Content accepts.
3. WHEN a tool schema contains a recursive `$ref`, THE Schema_Normalizer SHALL cut the recursion and replace the repeated reference with an object schema.
4. THE Schema_Normalizer SHALL produce the same output as OpenCode `ai/src/utils/gemini-json-schema.ts` for the shared test schemas.
5. WHEN a tool schema is already valid for Generate Content, THE Schema_Normalizer SHALL return a schema equal to the input.
6. THE Schema_Normalizer SHALL return the same output when applied to its own output.

### Requirement 10: Hide tool-call finish rows in the Timeline

**User Story:** As a user, I want consecutive tool calls to appear in one group, so that the Timeline is not broken up by "Finished: tool_calls" rows.

#### Acceptance Criteria

1. WHEN a Finish_Part has the reason `tool_calls`, THE Timeline SHALL omit the Finish_Part from the rendered rows.
2. WHEN a Finish_Part with the reason `tool_calls` lies between two tool rows, THE Timeline SHALL place both tool rows in the same Tool_Group.
3. WHEN a Finish_Part has a reason other than `tool_calls`, THE Timeline SHALL render the Finish_Part as before.
4. THE Timeline SHALL apply the hiding rule in `categoryOf` of `web/packages/app/src/session/logic/rows.ts`.

### Requirement 11: Preserve existing behavior

**User Story:** As a maintainer, I want the change to leave the agent loop, session store, server and prompts intact, so that the work stays within the agreed scope.

#### Acceptance Criteria

1. WHEN a provider rejects a reasoning option, THE System SHALL repeat the step without reasoning and show the reasoning-off notice through the Reasoning_Fallback.
2. THE System SHALL leave `internal/core/agent/prompts/build.txt` unchanged.
3. THE System SHALL keep the agent loop, session store and HTTP server interfaces that existed before this feature.
4. WHEN the Catalog fails to fetch the live models.dev data, THE Catalog SHALL serve the bundled snapshot.

### Requirement 12: Verification

**User Story:** As a maintainer, I want automated tests that compare request bodies with OpenCode output, so that regressions in the model layer are caught before release.

#### Acceptance Criteria

1. THE System SHALL include a Golden_Test for each of the protocols Anthropic Messages, Bedrock Converse, Gemini Generate Content, OpenAI Responses and OpenAI Chat Completions.
2. THE System SHALL include Golden_Test cases for Claude 3.7, Claude 4.5, Opus 4.5, Claude 4.6, Gemini 2.5, Gemini 3, a GPT-5 class model, DeepSeek and one OpenAI-compatible host.
3. THE Golden_Test expected bodies SHALL match the output that OpenCode `variant.ts` produces for the same protocol, provider, model and Effort.
4. WHEN the touched Go packages are built, THE build SHALL complete under `go build` and `go vet` without errors.
5. WHEN `go test` runs for the touched Go packages, THE tests SHALL pass.
6. THE System SHALL include a web test for `rows.ts` that covers Requirement 10 and runs in single-run mode.
7. WHERE API keys are available, THE System SHALL provide a documented manual smoke test with a short tool-using prompt that shows no reasoning-off notice, text between tool calls and no "Finished: tool_calls" rows.
