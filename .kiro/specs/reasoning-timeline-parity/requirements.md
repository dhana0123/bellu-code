# Requirements Document

## Introduction

This feature has two parts.

**Part A: Model reasoning end to end.** Bellu Code Next already parses reasoning output from every provider into `provider.ReasoningDelta` and streams it to the timeline as reasoning parts (`reasoning.delta` events with `time_start`/`time_end`). No caller ever requests reasoning, though: `agent.PromptInput.Option` (`internal/core/agent/runner.go:108`) is never set by `httpapi/prompt_refs.go`, `session.go`, `recover.go`, `schedule.go`, or `agent/subagent.go`. As a result, the ThoughtBlock rarely shows anything. This part adds a per-model reasoning effort level, picked in the composer, persisted with the other composer picks, sent with each prompt, and mapped to each provider's native request fields (Anthropic `thinking`, OpenAI Responses `reasoning` with a summary, OpenAI-compatible `reasoning_effort`, Google `thinkingConfig`, Bedrock thinking fields). Anthropic extended thinking with tool use needs the signed thinking blocks of earlier assistant turns replayed unchanged, so this part also captures, persists, and replays thinking signatures and redacted thinking blocks.

**Part B: Timeline display settings parity with old Bellu Code.** The old app (`/home/ubuntu/bellucode/packages/session-ui/src/timeline/detail.ts`, `packages/app/src/settings/general/general.tsx`) offered timeline presets, per-category placement and detail expansion, a per-turn changed-files toggle, background activity position, and timeline width. The new app has only the Thinking setting (`web/packages/app/src/session/logic/timeline-prefs.ts`), and tool grouping is hard-coded in `session/logic/rows.ts` and `session/tools/tool-group.tsx`. This part brings over the full model, keeps it in browser localStorage, and folds the existing Thinking setting into it, migrating the stored `bellu.timeline.thinking` value.

Out of scope (already delivered): composer model/agent persistence, default agent "build", permission/question dock styling, IsoLoader, and the standalone Thinking setting as it exists today.

## Glossary

- **Reasoning_Effort**: The reasoning level for one model. One of `off`, `low`, `medium`, `high`.
- **Reasoning_Capable_Model**: A model whose catalog entry has `Capabilities.Reasoning == true` (`internal/core/catalog/catalog.go`).
- **Composer**: The prompt input surface in `web/packages/app/src/session/composer.tsx`, including the model, agent, and Reasoning_Effort pickers.
- **Composer_Picks_Store**: The browser localStorage persistence that already stores the Composer's model and agent picks.
- **Prompt_API**: The Go HTTP handlers that accept prompts and build `agent.PromptInput` (`internal/core/httpapi`).
- **Prompt_Caller**: Any Go code path that builds an `agent.PromptInput`: user prompts, session continue/retry, recovery, scheduled prompts, and subagent launches.
- **Agent_Runner**: The agent loop in `internal/core/agent` (`runner.go`, `turn.go`, `request.go`) that sends provider requests and records message parts.
- **Reasoning_Mapper**: The backend component that turns a Reasoning_Effort plus model metadata into provider-specific request options.
- **Provider_Adapter**: One provider implementation under `internal/core/provider` (anthropic, openai, openaicompat, google, bedrock).
- **Reasoning_Part**: A stored message part of type `reasoning` (`session.PartReasoning`).
- **Thinking_Signature**: The opaque `signature` string Anthropic attaches to a thinking block, delivered by `signature_delta` stream events.
- **Redacted_Thinking_Block**: An Anthropic `redacted_thinking` content block carrying an opaque `data` string.
- **Session_Store**: The Go persistence layer for messages and parts (`internal/core/session`).
- **Timeline**: The session message list in the web UI that renders text, tools, reasoning, notices, and subagent rows.
- **Timeline_Category**: One of `shell`, `edit`, `thinking`, `subagents`, `notices`, `tools`, `commentary`.
- **Placement**: How a Timeline_Category is shown. One of `separate` (its own row), `grouped` (folded into a tool group row), `hidden`.
- **Details**: Initial expansion of a row's body for the `shell`, `edit`, and `thinking` categories. One of `expanded`, `collapsed`.
- **Timeline_Detail**: The full set of Placement values for all seven Timeline_Category values plus Details for `shell`, `edit`, and `thinking`.
- **Timeline_Preset**: A named Timeline_Detail value. One of `everything`, `detailed`, `compact`, `quiet`, `messages`, with the values listed in Requirement 9.
- **Timeline_Settings**: Timeline_Detail plus `showTurnDiffs` (boolean), `backgroundActivity` (`off`, `left`, `center`, `right`), and `timelineWidth` (`focused`, `comfortable`, `wide`).
- **Timeline_Settings_Store**: The web module that reads, validates, writes, and broadcasts Timeline_Settings using browser localStorage. Replaces `timeline-prefs.ts`.
- **Settings_Page**: Settings → Appearance → Timeline in the web app.
- **Row_Builder**: The logic in `session/logic/rows.ts` that converts message parts into Timeline rows and tool groups.
- **Legacy_Thinking_Key**: The localStorage key `bellu.timeline.thinking`, holding `expanded`, `collapsed`, or `hidden`.

## Requirements

### Requirement 1: Reasoning effort picker in the Composer

**User Story:** As a developer, I want to choose how hard the model thinks for each model I use, so that I can trade speed and cost against answer quality the way other coding agents allow.

#### Acceptance Criteria

1. WHILE the selected model is a Reasoning_Capable_Model, THE Composer SHALL display a Reasoning_Effort picker offering exactly the four options `off`, `low`, `medium`, and `high`, with the Reasoning_Effort currently in effect for that model shown as selected.
2. WHILE the selected model is not a Reasoning_Capable_Model, THE Composer SHALL hide the Reasoning_Effort picker and SHALL keep any Reasoning_Effort saved for other models unchanged.
3. WHEN the user selects a Reasoning_Effort, THE Composer_Picks_Store SHALL save that Reasoning_Effort keyed by the provider ID and model ID of the selected model, and SHALL leave the saved Reasoning_Effort of every other provider ID and model ID pair unchanged.
4. WHEN the user switches to a Reasoning_Capable_Model, THE Composer SHALL show, within the same render as the model change, the Reasoning_Effort saved for that provider ID and model ID pair, or `medium` when none is saved.
5. IF no Reasoning_Effort is saved for a Reasoning_Capable_Model, THEN THE Composer SHALL use `medium` as the Reasoning_Effort for that model without writing a value to the Composer_Picks_Store.
6. IF the stored Reasoning_Effort value for a model is not exactly one of the lowercase strings `off`, `low`, `medium`, `high`, THEN THE Composer_Picks_Store SHALL return `medium` for that model.
7. WHEN the page reloads, THE Composer SHALL restore the saved Reasoning_Effort for the selected model before the user can submit the first prompt.
8. IF browser localStorage is unavailable or a write to the Composer_Picks_Store fails, THEN THE Composer SHALL keep the selected Reasoning_Effort in memory for the current page, keep submitting it with prompts, and show no error to the user.

### Requirement 2: Send the reasoning effort with every prompt

**User Story:** As a developer, I want my reasoning choice to reach the backend on every turn, including retries, recovery, scheduled runs, and subagents, so that reasoning behaves the same however a turn starts.

#### Acceptance Criteria

1. WHEN the Composer submits a prompt for a Reasoning_Capable_Model, THE Composer SHALL include the selected Reasoning_Effort in the prompt request body.
2. WHEN the Composer submits a prompt for a model that is not a Reasoning_Capable_Model, THE Composer SHALL omit the Reasoning_Effort from the prompt request body.
3. WHEN the Prompt_API receives a valid prompt request containing a Reasoning_Effort, THE Prompt_API SHALL pass the Reasoning_Effort to the Agent_Runner through `agent.PromptInput`.
4. IF the Prompt_API receives a Reasoning_Effort value that is not exactly one of the lowercase strings `off`, `low`, `medium`, `high` (including the empty string), THEN THE Prompt_API SHALL respond with HTTP 400 and an error message naming the allowed values, and SHALL create no user message and start no turn.
5. IF a prompt request omits the Reasoning_Effort, THEN THE Prompt_API SHALL use `medium` when the model is a Reasoning_Capable_Model and no Reasoning_Effort when the model is not a Reasoning_Capable_Model.
6. THE Session_Store SHALL record on each user message the Reasoning_Effort used for that message, or no Reasoning_Effort when the model is not a Reasoning_Capable_Model, and SHALL return the same value after a backend restart.
7. WHEN a Prompt_Caller continues, retries, recovers, or reschedules a session turn, THE Prompt_Caller SHALL reuse the Reasoning_Effort recorded on the originating user message.
8. IF the originating user message has no recorded Reasoning_Effort and the model is a Reasoning_Capable_Model, THEN THE Prompt_Caller SHALL use `medium`.
9. WHEN the Agent_Runner launches a subagent on the same provider ID and model ID as the parent turn, THE Agent_Runner SHALL pass the parent turn's Reasoning_Effort to the subagent prompt, including `off`.
10. WHEN the Agent_Runner launches a subagent on a different provider ID or model ID, THE Agent_Runner SHALL use `medium` for a Reasoning_Capable_Model and no Reasoning_Effort otherwise.

### Requirement 3: Map the reasoning effort to provider requests

**User Story:** As a developer, I want each provider to receive its own native reasoning settings, so that reasoning works on Anthropic, OpenAI, OpenAI-compatible, Google, and Bedrock models.

#### Acceptance Criteria

1. WHILE the model used for a request step is not a Reasoning_Capable_Model, THE Reasoning_Mapper SHALL produce no reasoning options, leaving the provider request identical to the request produced before this feature; the Reasoning_Mapper SHALL evaluate capability against the model resolved for each step, so a step whose resolved model differs from the turn's starting model uses the resolved model's capability.
2. WHEN the Reasoning_Effort is `off`, THE Reasoning_Mapper SHALL produce no reasoning options for every Provider_Adapter.
3. WHEN the Reasoning_Effort is `low`, `medium`, or `high` for an Anthropic model, THE Reasoning_Mapper SHALL produce `thinking: {type: "enabled", budget_tokens: B}` where B before clamping is 2048 for `low`, 8192 for `medium`, and 24576 for `high`, clamped by the existing Anthropic `fitThinking` rule (at least 1024 and less than `max_tokens`).
4. IF `max_tokens` for an Anthropic or Bedrock Anthropic request is 1024 or less, THEN THE Reasoning_Mapper SHALL omit the `thinking` option and the request SHALL be sent without reasoning options.
5. WHEN the Reasoning_Effort is `low`, `medium`, or `high` for an OpenAI Responses model, THE Reasoning_Mapper SHALL produce a `reasoning` object with `effort` equal to the Reasoning_Effort and `summary` equal to `auto`.
6. WHEN the Reasoning_Effort is `low`, `medium`, or `high` for an OpenAI-compatible model, THE Reasoning_Mapper SHALL produce `reasoning_effort` equal to the Reasoning_Effort.
7. WHEN the Reasoning_Effort is `low`, `medium`, or `high` for a Google model, THE Reasoning_Mapper SHALL produce `thinkingConfig` with `includeThoughts: true` and `thinkingBudget` before clamping of 1024 for `low`, 8192 for `medium`, and 24576 for `high`, clamped by the existing Google `fitThinking` rule (at least 512 and less than the output limit when the output limit is known).
8. WHEN the Reasoning_Effort is `low`, `medium`, or `high` for a Bedrock Anthropic model, THE Reasoning_Mapper SHALL produce the Bedrock thinking fields with the same unclamped budgets and clamping as Requirement 3.3.
9. THE Reasoning_Mapper SHALL produce, for each provider family, a budget or effort rank before clamping that strictly increases from `low` to `medium` to `high`.
10. WHEN a Provider_Adapter receives reasoning options, THE Provider_Adapter SHALL merge the reasoning options into the request body, replacing any same-named reasoning key from other option sources, while keeping every non-reasoning field unchanged.
11. WHEN the Reasoning_Effort is `low`, `medium`, or `high` for a Bedrock model that is not an Anthropic model, THE Reasoning_Mapper SHALL produce no reasoning options.

### Requirement 4: Reasoning failures do not break turns

**User Story:** As a developer, I want a turn to finish even when a provider rejects or mishandles reasoning settings, so that turning reasoning on never costs me a working session.

#### Acceptance Criteria

1. IF a request that carried reasoning options fails with a provider error of kind `invalid_request` before any content or reasoning delta of that request has been received, THEN THE Agent_Runner SHALL retry the same request exactly once without reasoning options.
2. IF a request that carried reasoning options fails with any other error kind, or fails after at least one content or reasoning delta was received, THEN THE Agent_Runner SHALL handle the error through the existing turn error and retry paths without removing reasoning options.
3. WHEN the Agent_Runner retries a request without reasoning options, THE Agent_Runner SHALL record one notice part on the turn stating that reasoning was turned off for this turn and including the provider's error message, truncated to the first 500 characters.
4. WHEN a retry without reasoning options has started for a turn, THE Agent_Runner SHALL send every remaining request step of that turn without reasoning options and record no further reasoning-off notice for that turn, and the next turn SHALL again use the recorded Reasoning_Effort.
5. IF the retry without reasoning options also fails, THEN THE Agent_Runner SHALL fail the turn with the error from the retry through the existing turn error path and keep the notice part from Requirement 4.3.
6. IF a reasoning stream event cannot be decoded or lacks its text, signature, or data field, THEN THE Provider_Adapter SHALL skip that event without emitting a `provider.ReasoningDelta` for it, log the event type at warn level, and continue the stream.
7. WHEN a request step or turn ends by completion, error, or user abort while a Reasoning_Part is still open, THE Agent_Runner SHALL set `time_end` on that Reasoning_Part to the end time, no earlier than its `time_start`, and publish the updated Reasoning_Part to the Timeline.

### Requirement 5: Capture Anthropic thinking signatures and redacted thinking

**User Story:** As a developer using Claude with tools, I want the system to keep the signed thinking blocks Claude returns, so that multi-step tool turns with thinking keep working.

#### Acceptance Criteria

1. WHEN the Anthropic Provider_Adapter receives a `signature_delta` event whose content block index belongs to an open `thinking` content block, THE Provider_Adapter SHALL append the signature text to the Thinking_Signature of that block, keeping the order in which the `signature_delta` events arrived.
2. WHEN a `thinking` content block receives `content_block_stop`, THE Provider_Adapter SHALL emit to the Agent_Runner the complete Thinking_Signature for that block, together with the end of that block, before it emits any part from a later content block.
3. WHEN the Agent_Runner receives a Thinking_Signature, THE Agent_Runner SHALL store the Thinking_Signature on the Reasoning_Part created for that same `thinking` content block, and SHALL set `time_end` on that Reasoning_Part.
4. WHEN the Anthropic Provider_Adapter receives a `redacted_thinking` content block with a non-empty `data` string, THE Provider_Adapter SHALL emit the block's `data` string to the Agent_Runner in its position among the content blocks of the response.
5. WHEN the Agent_Runner receives a Redacted_Thinking_Block, THE Agent_Runner SHALL store the Redacted_Thinking_Block as a new Reasoning_Part marked redacted, with empty text, its `data` string, its position among the assistant message parts, and `time_start` and `time_end` both set to the time of receipt.
6. THE Session_Store SHALL persist and reload the text, the Thinking_Signature, the redacted flag, and the redacted `data` of each Reasoning_Part byte for byte, with no trimming, re-encoding, or truncation.
7. IF a Reasoning_Part is marked redacted, THEN THE Timeline SHALL show the Reasoning_Part as a thinking row with the label "Redacted thinking", no body text, and no in-progress indicator, subject to the thinking Placement of Requirement 10.
8. THE Agent_Runner SHALL store each Anthropic `thinking` or `redacted_thinking` content block as exactly one Reasoning_Part, and SHALL NOT merge two such blocks into one Reasoning_Part even when they arrive back to back with no text or tool call between them.
9. IF a `thinking` content block ends without a `content_block_stop`, or receives no `signature_delta` with non-empty text before its `content_block_stop`, THEN THE Agent_Runner SHALL store the Reasoning_Part with its received text and no Thinking_Signature.
10. THE Timeline and the events published to the web client SHALL NOT display or include any Thinking_Signature or redacted `data` string.

### Requirement 6: Replay signed thinking blocks to Anthropic

**User Story:** As a developer using Claude with tools, I want earlier thinking blocks sent back exactly as Claude produced them, so that Anthropic accepts follow-up requests in the same tool loop.

#### Acceptance Criteria

1. WHEN the Agent_Runner builds an Anthropic or Bedrock Anthropic request containing an earlier assistant message whose recorded provider ID and model ID both equal those of the current request, THE Agent_Runner SHALL include each Reasoning_Part of that message that has a non-empty Thinking_Signature as a `thinking` block whose text and signature are byte-identical to the stored values.
2. WHEN the Agent_Runner builds an Anthropic or Bedrock Anthropic request containing an earlier assistant message whose recorded provider ID and model ID both equal those of the current request, THE Agent_Runner SHALL include each redacted Reasoning_Part of that message as a `redacted_thinking` block whose `data` is byte-identical to the stored value.
3. THE Agent_Runner SHALL order the replayed `thinking`, `redacted_thinking`, text, and `tool_use` blocks of each assistant message by the stored position of their parts, so that each replayed thinking block comes before every text and `tool_use` block that followed it in the original assistant message and after every block that preceded it.
4. IF a Reasoning_Part has no Thinking_Signature or an empty Thinking_Signature and is not redacted, THEN THE Agent_Runner SHALL leave the Reasoning_Part out of the Anthropic request.
5. IF an earlier assistant message has a recorded provider ID or model ID different from the current request, THEN THE Agent_Runner SHALL leave that message's Reasoning_Parts out of the Anthropic request and keep that message's text and `tool_use` blocks.
6. WHILE the current request carries no `thinking` option, because the Reasoning_Effort is `off` (Requirement 3.2), the model is not a Reasoning_Capable_Model (Requirement 3.1), or the budget was omitted (Requirement 3.4), THE Agent_Runner SHALL leave all Reasoning_Parts out of the Anthropic request.
7. WHEN the Agent_Runner builds a request for a provider other than Anthropic or Bedrock Anthropic, THE Agent_Runner SHALL leave stored Thinking_Signatures and redacted data out of the request.
8. IF an earlier assistant message has no text block and no `tool_use` block to send, THEN THE Agent_Runner SHALL leave the whole message out of the request, including its signed and redacted Reasoning_Parts.

### Requirement 7: Reasoning appears in the Timeline

**User Story:** As a developer, I want to see the model's thinking stream into the Timeline while it works, so that I can follow what the agent is doing.

#### Acceptance Criteria

1. WHEN the Agent_Runner receives a `provider.ReasoningDelta` with non-empty text, THE Agent_Runner SHALL publish, within the same stream iteration, one `reasoning.delta` event carrying the session ID, the message ID, the part ID of the open Reasoning_Part, and the delta text.
2. WHEN the Agent_Runner opens a new Reasoning_Part, THE Agent_Runner SHALL publish the part's first `message.part.updated` event before the first `reasoning.delta` event for that part.
3. WHEN the Timeline receives a `reasoning.delta` event whose part ID matches a thinking row, THE Timeline SHALL append the delta text to the end of that row's text, so that after the Reasoning_Part closes the row text equals the stored Reasoning_Part text.
4. IF the Timeline receives a `reasoning.delta` event whose part ID matches no thinking row, THEN THE Timeline SHALL discard the delta and show the stored text of that part when its next `message.part.updated` event arrives.
5. WHILE a Reasoning_Part has `time_start` and no `time_end`, THE Timeline SHALL show the thinking row with an in-progress indicator and no elapsed time.
6. WHEN a Reasoning_Part has both `time_start` and `time_end`, THE Timeline SHALL remove the in-progress indicator and show the elapsed thinking time as floor((`time_end` − `time_start`) / 1000) whole seconds, with any value below 1 second shown as less than one second.
7. WHEN the OpenAI Provider_Adapter receives a `response.reasoning_summary_text.delta`, `response.reasoning_text.delta`, or `response.reasoning.delta` event with non-empty delta text, THE Provider_Adapter SHALL emit the delta text unchanged as a `provider.ReasoningDelta`, and SHALL emit nothing for such an event with empty delta text.
8. WHEN the session page reloads, THE Timeline SHALL show each stored Reasoning_Part with its stored text and the in-progress or elapsed-time state given by Requirements 7.5 and 7.6.

### Requirement 8: Timeline settings model and storage

**User Story:** As a developer, I want my timeline display choices saved in my browser, so that the timeline looks the same every time I open the app.

#### Acceptance Criteria

1. THE Timeline_Settings_Store SHALL store all Timeline_Settings fields as one JSON object under a single browser localStorage key whose name includes a schema version number, and SHALL store no Timeline_Settings field under any other key.
2. WHEN the Timeline_Settings_Store reads settings and neither the Timeline_Settings key nor the Legacy_Thinking_Key is present, THE Timeline_Settings_Store SHALL use the `compact` Timeline_Preset values from Requirement 9.4 as Timeline_Detail, `showTurnDiffs` false, `backgroundActivity` `left`, and `timelineWidth` `comfortable`.
3. IF the stored Timeline_Settings value is not valid JSON, or is valid JSON but not an object (for example `null`, an array, a number, or a string), THEN THE Timeline_Settings_Store SHALL use the defaults from Requirement 8.2 for every field.
4. IF a stored Timeline_Settings field is missing or holds a value outside its allowed set, THEN THE Timeline_Settings_Store SHALL use the Requirement 8.2 default for that field only and keep every other valid field, where each category's Placement and each category's Details count as separate fields and unknown extra fields are ignored.
5. IF localStorage is unavailable or a write throws, THEN THE Timeline_Settings_Store SHALL apply the change in memory for the rest of the current page session, show no error to the user, and leave the previously stored value unchanged.
6. WHEN any Timeline_Settings value changes in the current tab, THE Timeline_Settings_Store SHALL update the Settings_Page controls and every open Timeline in that tab without a page reload, before the next user interaction is processed.
7. WHEN another browser tab of the same origin writes the Timeline_Settings key, THE Timeline_Settings_Store SHALL parse the new value with the rules of Requirements 8.3 and 8.4 and apply it in the current tab within 1 second, without a page reload.
8. WHEN another browser tab of the same origin removes the Timeline_Settings key, THE Timeline_Settings_Store SHALL apply the defaults from Requirement 8.2 in the current tab within 1 second.
9. FOR ALL valid Timeline_Settings values, serializing then parsing SHALL produce an equal Timeline_Settings value (round-trip property).
10. FOR ALL strings, including the empty string, parsing SHALL return a valid Timeline_Settings value without throwing (total parse property).

### Requirement 9: Timeline presets

**User Story:** As a developer, I want one-click presets for how much detail the timeline shows, so that I can switch between full detail and a quiet transcript.

#### Acceptance Criteria

1. THE Settings_Page SHALL offer exactly the Timeline_Presets Everything, Detailed, Compact, Quiet, and Messages, in that order, as mutually exclusive options of one preset selector.
2. THE Timeline_Settings_Store SHALL define the `everything` Timeline_Preset as every Placement `separate` and every Details `expanded`.
3. THE Timeline_Settings_Store SHALL define the `detailed` Timeline_Preset as shell `separate`/`expanded`, edit `separate`/`expanded`, thinking `grouped`/`collapsed`, subagents `separate`, notices `grouped`, tools `grouped`, commentary `separate`.
4. THE Timeline_Settings_Store SHALL define the `compact` Timeline_Preset as shell `grouped`/`collapsed`, edit `grouped`/`collapsed`, thinking `grouped`/`collapsed`, subagents `separate`, notices `grouped`, tools `grouped`, commentary `separate`.
5. THE Timeline_Settings_Store SHALL define the `quiet` Timeline_Preset as shell `hidden`/`collapsed`, edit `grouped`/`collapsed`, thinking `hidden`/`collapsed`, subagents `separate`, notices `hidden`, tools `hidden`, commentary `separate`.
6. THE Timeline_Settings_Store SHALL define the `messages` Timeline_Preset as every Placement `hidden` except commentary `separate`, with every Details `collapsed` (the old app's `text-only` preset).
7. WHEN the user selects a Timeline_Preset, THE Timeline_Settings_Store SHALL set all ten Timeline_Detail fields to that preset's values, persist the result per Requirement 8.1, and leave `showTurnDiffs`, `backgroundActivity`, and `timelineWidth` unchanged.
8. WHEN every Placement in Timeline_Detail equals a Timeline_Preset's Placement and every Details of a category whose Placement is not `hidden` equals that preset's Details, THE Settings_Page SHALL show that Timeline_Preset as selected.
9. WHEN Timeline_Detail matches no Timeline_Preset under the rule of Requirement 9.8, THE Settings_Page SHALL show the preset selector as "Custom" with none of the five presets selected.
10. THE Settings_Page SHALL display "Custom" only as a derived state and SHALL NOT offer "Custom" as a selectable option that changes Timeline_Detail.
11. FOR ALL Timeline_Presets, applying the preset then detecting the preset SHALL return the same Timeline_Preset (round-trip property).

### Requirement 10: Per-category placement and details

**User Story:** As a developer, I want to control each kind of timeline activity separately, so that I can, for example, see every shell command but fold reads and searches away.

#### Acceptance Criteria

1. THE Settings_Page SHALL show a Placement control offering exactly `separate`, `grouped`, and `hidden` for each of shell, edit, thinking, subagents, notices, tools, and commentary, each showing the current stored value.
2. THE Settings_Page SHALL show a Details control offering exactly `expanded` and `collapsed` for shell, edit, and thinking, and no Details control for subagents, notices, tools, or commentary.
3. WHILE a category's Placement is `hidden`, THE Settings_Page SHALL disable that category's Details control and keep its stored Details value unchanged.
4. WHEN the user changes one category's Placement or Details, THE Timeline_Settings_Store SHALL change only that field of Timeline_Detail, persist the result per Requirement 8.1, and leave every other Timeline_Settings field unchanged.
5. THE Row_Builder SHALL assign Reasoning_Parts to `thinking`; tools named exactly `shell`, `execute`, or `bash` to `shell`; tools named exactly `edit`, `write`, `patch`, or `apply_patch` to `edit`; tools named exactly `subagent` or `task` to `subagents`; compaction parts and notice parts to `notices`; and every other tool, including MCP tools and unknown tool names, to `tools`.
6. THE Row_Builder SHALL assign to `commentary` each assistant text part that is followed by a tool part within the same assistant message, and SHALL show every other assistant text part, including the final assistant text of each turn, as a separate row under every Timeline_Detail.
7. THE Row_Builder SHALL show attachment parts and finish parts as separate rows under every Timeline_Detail, independent of all Placement values.
8. WHILE a category's Placement is `separate`, THE Row_Builder SHALL give each part of that category its own Timeline row.
9. WHILE a category's Placement is `grouped`, THE Row_Builder SHALL merge each run of consecutive shown parts whose categories are `grouped` into one tool group row, where a run ends at any shown row that is not grouped and never spans two turns, hidden parts do not end a run, and a run of exactly one part renders as that part's own row.
10. WHILE a category's Placement is `hidden`, THE Row_Builder SHALL leave parts of that category out of the Timeline, except parts forced visible by Requirements 10.6, 10.11, and 10.13.
11. IF a tool part in a `hidden` category has status `error`, or has an open permission request or open question, THEN THE Row_Builder SHALL show that part as a separate row for as long as that condition holds.
12. WHILE a notice reports the outcome of a background shell or of a subagent and the notice's controlling Placement is not `hidden`, THE Row_Builder SHALL show the notice as a separate row, where the subagents Placement controls subagent outcomes and the notices Placement controls background shell outcomes.
13. IF a notice reports an error, a failed background shell, or a compaction that did not complete, THEN THE Row_Builder SHALL show the notice as a separate row regardless of Placement.
14. WHEN a shell, edit, or thinking row first renders in a session view, THE Timeline SHALL show the row body open if that category's Details is `expanded` and closed if it is `collapsed`; a later Details change SHALL apply to rows that first render after the change, and a row the user has opened or closed SHALL keep the user's state while the session view stays open.
15. FOR ALL message part sequences and Timeline_Detail values, the set of parts shown by the Row_Builder SHALL equal the input parts minus the parts in `hidden` categories that are not forced visible by Requirements 10.6, 10.11, and 10.13 (visibility invariant).
16. FOR ALL message part sequences and Timeline_Detail values, the Row_Builder SHALL keep the relative order of shown parts, including parts inside tool group rows, equal to their order in the input (order invariant).

### Requirement 11: Migrate the existing Thinking setting

**User Story:** As a developer who already picked a Thinking display, I want my choice carried over, so that the new settings do not reset what I set.

#### Acceptance Criteria

1. WHEN the Timeline_Settings_Store first reads settings on page load, the Timeline_Settings key is absent, and the Legacy_Thinking_Key holds exactly `expanded`, THE Timeline_Settings_Store SHALL use the defaults in Requirement 8.2 with thinking Placement `separate` and thinking Details `expanded`.
2. WHEN the Timeline_Settings_Store first reads settings on page load, the Timeline_Settings key is absent, and the Legacy_Thinking_Key holds exactly `collapsed`, THE Timeline_Settings_Store SHALL use the defaults in Requirement 8.2 with thinking Placement `separate` and thinking Details `collapsed`.
3. WHEN the Timeline_Settings_Store first reads settings on page load, the Timeline_Settings key is absent, and the Legacy_Thinking_Key holds exactly `hidden`, THE Timeline_Settings_Store SHALL use the defaults in Requirement 8.2 with thinking Placement `hidden` and thinking Details `collapsed`.
4. IF the Timeline_Settings key is absent and the Legacy_Thinking_Key holds any value other than exactly `expanded`, `collapsed`, or `hidden` (case-sensitive, including the empty string), THEN THE Timeline_Settings_Store SHALL use the defaults in Requirement 8.2 and complete the migration per Requirement 11.5.
5. WHEN the Timeline_Settings_Store completes a migration, THE Timeline_Settings_Store SHALL write the resulting Timeline_Settings under the Timeline_Settings key and then remove the Legacy_Thinking_Key.
6. IF writing the migrated Timeline_Settings fails, THEN THE Timeline_Settings_Store SHALL use the migrated values in memory for the current page session and leave the Legacy_Thinking_Key in place so the migration runs again on the next page load.
7. WHILE the Timeline_Settings key is present, whether or not its value is valid, THE Timeline_Settings_Store SHALL ignore the Legacy_Thinking_Key and leave it unchanged.
8. THE web app SHALL NOT write the Legacy_Thinking_Key, and THE Settings_Page SHALL NOT show a standalone Thinking control separate from the thinking category controls of Requirement 10.
9. THE ThoughtBlock component SHALL take its initial expansion from the thinking Details of Timeline_Detail, and THE Row_Builder SHALL take the ThoughtBlock's placement from the thinking Placement of Timeline_Detail.
10. FOR ALL Legacy_Thinking_Key values, including an absent key, running the migration twice SHALL produce the same Timeline_Settings as running the migration once (idempotence property).

### Requirement 12: Changed files per turn

**User Story:** As a developer, I want an optional summary of files changed at the end of each turn, so that I can review a turn's edits without scrolling through every tool row.

#### Acceptance Criteria

1. THE Settings_Page SHALL show a "Changed files per turn" toggle bound to `showTurnDiffs`, shown off when `showTurnDiffs` holds its default value of false from Requirement 8.2.
2. WHILE `showTurnDiffs` is true, WHEN an assistant turn is no longer running and the session diff scoped to that turn's user message lists at least one file, THE Timeline SHALL show one changed-files row directly after the last row of that turn and before the next user message.
3. THE changed-files row SHALL list every file in the turn-scoped session diff, in the order the diff returns them, showing for each file its path, its status (added, modified, or deleted), its added line count, and its removed line count.
4. WHILE an assistant turn is still running, or WHILE the turn-scoped session diff lists zero files or reports change tracking as disabled, THE Timeline SHALL show no changed-files row for that turn.
5. WHILE `showTurnDiffs` is false, THE Timeline SHALL leave out changed-files rows for every turn, and WHEN `showTurnDiffs` changes, THE Timeline SHALL add or remove changed-files rows within one render, without a page reload.
6. WHEN the user selects a file in a changed-files row, THE Timeline SHALL show that file's unified diff scoped to that turn only, and SHALL show "Binary file" or "No text changes" in place of the diff when the file has no text patch.
7. IF loading the turn-scoped session diff fails, THEN THE Timeline SHALL show the changed-files row with an error message describing the failure and a retry control, and SHALL keep every other row of the turn unchanged.

### Requirement 13: Background activity position

**User Story:** As a developer, I want to choose where running background work is shown around the Composer, or turn the indicator off, so that it fits my layout.

#### Acceptance Criteria

1. THE Settings_Page SHALL show a Background activity control with the options Off, Left, Center, and Right, bound to `backgroundActivity`, with Left selected when `backgroundActivity` holds its default value of `left` from Requirement 8.2.
2. WHILE `backgroundActivity` is `left`, `center`, or `right` and at least one background shell or subagent is running in the session, THE Composer SHALL show background activity chips aligned to the start edge, the horizontal center, or the end edge of the Composer lane respectively, within the same content column width as the Composer.
3. THE background activity chips SHALL show the number of running background items and, for each running subagent, a link to that subagent's session.
4. WHILE `backgroundActivity` is `off`, THE Composer SHALL leave out background activity chips and SHALL keep showing the todo pill, the running-subagents bar, and the activity chip of the status strip.
5. WHEN `backgroundActivity` changes, THE Composer SHALL move, show, or hide the background activity chips within one render, without a page reload.
6. WHEN the last running background shell or subagent in the session ends, THE Composer SHALL remove the background activity chips within one render of the event that reports the end.

### Requirement 14: Timeline width

**User Story:** As a developer, I want to choose how wide the timeline column is, so that it suits my screen size.

#### Acceptance Criteria

1. THE Settings_Page SHALL show a Timeline width control with the options Focused, Comfortable, and Wide, bound to `timelineWidth`, with Comfortable selected when `timelineWidth` holds its default value of `comfortable` from Requirement 8.2.
2. WHEN the page loads, THE Timeline_Settings_Store SHALL set the `data-timeline-width` attribute on the document root element to the stored `timelineWidth` before the first Timeline render.
3. WHEN `timelineWidth` changes, THE Timeline_Settings_Store SHALL set the `data-timeline-width` attribute on the document root element to the new value within one render, without a page reload.
4. THE Timeline and the Composer SHALL size their content column from one shared width token keyed by `data-timeline-width`, so that both columns have the same maximum width for every `timelineWidth` value.
5. THE shared width token SHALL give Comfortable a maximum content column width of 688px (the current session screen width), Focused a maximum width less than 688px, and Wide a maximum width greater than 688px, with the exact Focused and Wide values defined in the design.
6. WHILE the session pane is narrower than the maximum width for the current `timelineWidth`, THE Timeline and the Composer SHALL fill the available pane width minus their existing horizontal padding, with no horizontal scrollbar.

## Correctness Properties (for property-based testing)

These summarize the properties above and add the backend mapping and replay properties. The design document will turn them into concrete test properties.

1. **Timeline settings round-trip** (Req 8.9): for all valid Timeline_Settings `s`, `parse(serialize(s)) == s`.
2. **Total parse with field-level fallback** (Req 8.3, 8.4, 8.10): for all strings and all JSON objects with arbitrary field values, `parse` returns a valid Timeline_Settings; each valid input field is kept, and each invalid field equals its default.
3. **Preset round-trip** (Req 9.11): for all presets `p`, `detectPreset(applyPreset(s, p).detail) == p` for any starting settings `s`, and `applyPreset` leaves `showTurnDiffs`, `backgroundActivity`, and `timelineWidth` unchanged.
4. **Single-field edit isolation** (Req 10.4): for all Timeline_Detail values and any single category edit, every other field stays equal.
5. **Row visibility and order invariants** (Req 10.15, 10.16): for all generated part sequences and Timeline_Detail values, shown parts equal input minus hidden-and-not-forced parts, in input order. Every forced-visible part (final assistant text per 10.6, attachment and finish parts per 10.7, error or pending permission/question tool parts per 10.11, error notices per 10.13) is always shown.
6. **Legacy migration idempotence** (Req 11.10): migrating twice equals migrating once, and any unknown legacy value yields the defaults.
7. **Reasoning effort parse fallback** (Req 1.6): for all strings, the stored-effort parser returns one of the four levels, and returns `medium` for any string outside them.
8. **Per-provider reasoning mapping** (Req 3.1–3.9): for all (provider family, capability flag, effort, max_tokens) tuples: non-capable models and `off` produce no options; Anthropic and Bedrock Anthropic unclamped budgets are 2048/8192/24576 for low/medium/high, clamped to `1024 <= budget < max_tokens`, and the option is absent when `max_tokens <= 1024`; Google unclamped budgets are 1024/8192/24576 with a minimum of 512; Bedrock non-Anthropic models produce no options; OpenAI always pairs effort with `summary: "auto"`; Google always sets `includeThoughts: true`; the unclamped budget or effort rank is monotonic from low to high.
9. **Non-reasoning fields untouched** (Req 3.10): for all request bodies and reasoning options, merging the options changes only the reasoning keys.
10. **Signature persistence round-trip** (Req 5.6): for all Reasoning_Parts with arbitrary text, signature, and redacted data, storing then loading yields identical values.
11. **Signature replay preserves blocks** (Req 6.1–6.4, 6.8): for all generated assistant histories, the Anthropic request's thinking and redacted thinking blocks equal, in order and byte for byte, the signed and redacted Reasoning_Parts of same-model messages; unsigned reasoning never appears; each replayed block comes before the text and tool_use blocks it preceded.
12. **Cross-provider isolation** (Req 6.5, 6.7): for all histories that mix providers, signatures and redacted data never appear in requests to a different provider or model.
13. **Reasoning failure fallback** (Req 4.1–4.5): with a mocked provider that rejects reasoning options, a turn makes exactly one retry without reasoning options and either completes or fails with the retry's error.
