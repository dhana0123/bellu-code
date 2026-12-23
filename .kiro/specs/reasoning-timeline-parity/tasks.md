# Implementation Plan: reasoning-timeline-parity

## Overview

Backend first (Go, `internal/core`), then web (TypeScript, `web/packages/app`). Each step builds on the previous one: provider types and the Reasoning_Mapper, adapter mapping, Anthropic/Bedrock capture, store migration, agent effort and fallback, replay, HTTP API and client types. Then the composer picker, the Timeline_Settings_Store, the Row_Builder, the settings UI, and the changed-files row, background activity and width token.

Commands: `go test ./internal/core/...`, `pnpm -C web/packages/app run typecheck`, `pnpm -C web/packages/app exec vitest run`, `pnpm -C web run clientgen`.

## Tasks

- [x] 1. Provider types and Reasoning_Mapper
  - [x] 1.1 Add reasoning types to `internal/core/provider`
    - `Effort` constants and `ParseEffort`, `Request.Reasoning`, `Message.Blocks` with `Block`/`BlockKind`, `ReasoningEnd`, `RedactedReasoning` (both `isPart()`), `Error.ReasoningSent` (`json:"-"`)
    - Add the new parts to the `streamprop` generator alphabet; existing type switches ignore them
    - _Requirements: 2.4, 3.1, 4.1, 5.2, 5.4, 6.1_
  - [x] 1.2 Write property test for effort parsing
    - **Property 1: Effort parsing accepts exactly four values** (`provider/effort_property_test.go`; the 400 side is covered in 7.3)
    - **Validates: Requirements 2.4**
  - [x] 1.3 Create `internal/core/provider/reasoning` package
    - `Active`, `AnthropicBudget`, `GoogleBudget`, `Anthropic`, `OpenAIResponses`, `Compat`, `Google`, `Bedrock`, `IsBedrockAnthropic`, `Merge` as pure functions per the design's per-provider mapping table
    - _Requirements: 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9, 3.10, 3.11_
  - [x] 1.4 Write property test for the mapper
    - **Property 4: Per-provider reasoning mapping**
    - **Validates: Requirements 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9, 3.11**

- [x] 2. Map effort in each Provider_Adapter
  - [x] 2.1 Record pre-feature golden request bodies
    - Golden-body unit tests per adapter (`anthropic`, `openai`, `openaicompat`, `google`, `bedrock`), captured before 2.2–2.6 change `buildBody`/`buildInput`
    - _Requirements: 3.1_
  - [x] 2.2 Anthropic: merge `reasoning.Anthropic` in `buildBody` after `cfg.Options`/`req.Options`, before `fitThinking`; set `ReasoningSent` on errors when `Merge` wrote a key
    - _Requirements: 3.3, 3.4, 3.10, 4.1_
  - [x] 2.3 OpenAI Responses: merge `reasoning.OpenAIResponses` after the existing `reasoning_effort`/`reasoning_summary` folding; set `ReasoningSent`
    - _Requirements: 3.5, 3.10, 4.1_
  - [x] 2.4 OpenAI-compatible (covers azure chat, copilot, openrouter, xai, bellu, local): merge `reasoning.Compat`; set `ReasoningSent`
    - _Requirements: 3.6, 3.10, 4.1_
  - [x] 2.5 Google: put `reasoning.Google` as `thinkingConfig` before the move into `generationConfig`; set `ReasoningSent`
    - _Requirements: 3.7, 3.10, 4.1_
  - [x] 2.6 Bedrock: put `reasoning.Bedrock` as `opts["thinking"]` in `buildInput` before `thinkingFields`/`applyBindingDefault`; nothing for non-Anthropic models; set `ReasoningSent`
    - _Requirements: 3.8, 3.10, 3.11, 4.1_
  - [x] 2.7 Write property test for reasoning-key isolation
    - **Property 5: Reasoning touches only reasoning keys** (shared request generator in `provider/streamprop`)
    - **Validates: Requirements 3.1, 3.10**

- [x] 3. Capture signatures and redacted thinking
  - [x] 3.1 Anthropic `parse`: `signature_delta` accumulation per open thinking index, `ReasoningEnd{Signature}` on `content_block_stop`, `RedactedReasoning` for non-empty `redacted_thinking`, warn-and-skip for malformed or field-less reasoning events
    - _Requirements: 4.6, 5.1, 5.2, 5.4, 5.9_
  - [x] 3.2 Bedrock `stream`: signature deltas by `ContentBlockIndex`, base64 `RedactedReasoning`, `ReasoningEnd` on `ContentBlockStop` of a reasoning block
    - _Requirements: 4.6, 5.1, 5.2, 5.4_
  - [x] 3.3 Write property test for stream capture (Anthropic and Bedrock)
    - **Property 7: Anthropic and Bedrock streams capture signatures and redacted blocks**
    - **Validates: Requirements 4.6, 5.1, 5.2, 5.4**
  - [x] 3.4 Write property test for OpenAI reasoning pass-through
    - **Property 13: OpenAI reasoning events pass through unchanged** (extend `openai/stream_property_test.go`)
    - **Validates: Requirements 7.7**

- [x] 4. Session store migration
  - [x] 4.1 Add migration `0020_reasoning_timeline.sql` and types
    - Columns `message.reasoning_effort`, `message.notice`, `part.secret`, `session_inbox.reasoning_effort`, `session_inbox.notice`; extend cols/scan/insert helpers
    - `PartNotice`, `Notice`, `PartSecret` (`json:"-"` on `Part.Secret`), `Message`/`InboxItem` fields
    - `UpsertPart` writes `secret` and keeps the stored one when `Secret == nil`; fork copy includes `secret`; `Store.LatestReasoningEffort`
    - _Requirements: 2.6, 5.6, 5.10, 10.12_
  - [x] 4.2 Write property test for store round trip
    - **Property 6: Reasoning data round trip in the store** (extend `session/roundtrip_property_test.go`)
    - **Validates: Requirements 2.6, 5.6**

- [x] 5. Agent effort, streaming and fallback
  - [x] 5.1 Add effort helpers and capability flag
    - `agent/reasoning.go`: `StepEffort`, `RecordEffort`, `SubagentEffort`, `recordedEffort`, `fallbackApplies`, `noticeText`
    - `ResolvedModel.Reasoning`, `ReasoningResolver` in `model.go`, filled by `TurnResolve`; implement in `modelpick.Resolver`
    - _Requirements: 2.5, 2.7, 2.8, 2.9, 2.10, 3.1, 4.3, 4.4_
  - [x] 5.2 Write property test for effort tables
    - **Property 2: Effort resolution tables**
    - **Validates: Requirements 2.5, 2.8, 2.9, 2.10, 3.1, 4.4**
  - [x] 5.3 Write property test for recorded effort
    - **Property 3: Recorded effort comes from the newest real user message**
    - **Validates: Requirements 2.7**
  - [x] 5.4 Extend `streamWriter` and the step type switch
    - `liveText.signature`, `reasoningEnd(sig)`, `redacted(data)`, `commitLocked` passes `Secret`; handle `ReasoningEnd` and `RedactedReasoning` in `step`; keep `close()` setting `time_end`
    - _Requirements: 4.7, 5.3, 5.5, 5.8, 5.9, 7.1, 7.2_
  - [x] 5.5 Write property test for one part per thinking block
    - **Property 8: One stored Reasoning_Part per thinking block**
    - **Validates: Requirements 4.7, 5.3, 5.5, 5.8, 5.9, 7.1, 7.2**
  - [x] 5.6 Write property test for secret isolation
    - **Property 9: Secrets never leave the backend**
    - **Validates: Requirements 5.10**
  - [x] 5.7 Wire effort into turns and add the fallback
    - `PromptInput.Reasoning`; `Submit`/`userMessage`/`beginLocked` carry `ReasoningEffort` via the Inbox item
    - `turn.run` fills effort from `recordedEffort` when empty; `req.Reasoning = StepEffort(...)` per step, wrap-up step off (D6)
    - Fallback: one redo without reasoning, one `notice` part, `reasoningOff` for the rest of the turn, `rejected` attempt completes without error; redo failure uses existing path
    - `CallScope.Model`/`Reasoning` set in `runTool`; extend `provider/fake` with scripted errors and `ReasoningSent`
    - _Requirements: 2.6, 2.7, 2.8, 3.1, 4.1, 4.2, 4.3, 4.4, 4.5_
  - [x] 5.8 Write property test for the fallback
    - **Property 12: Reasoning fallback**
    - **Validates: Requirements 4.1, 4.2, 4.3, 4.4, 4.5**
  - [x] 5.9 Pass effort to subagents in `subagent.go`
    - `pin.Reasoning = SubagentEffort(scope.Reasoning, scope.Model, childModel, capable)`; `ResumeBackground` leaves it empty
    - _Requirements: 2.9, 2.10_
  - [x] 5.10 Write agent unit tests
    - Subagent on same and different model; `time_end` on completion, error and abort mid-reasoning; wrap-up step sends `Reasoning == ""`
    - _Requirements: 2.9, 2.10, 4.7_

- [x] 6. Replay signed thinking
  - [x] 6.1 Build `Message.Blocks` in `appendAssistant`
    - New `providerID, modelID` parameters through `toProviderMessagesImages`/`ModelMessages`/`BuildRequest`; ordered blocks, reasoning only for same provider and model, existing early return kept first, `Text`/`ToolCalls` unchanged
    - _Requirements: 6.1, 6.2, 6.3, 6.4, 6.5, 6.8_
  - [x] 6.2 Send blocks in Anthropic `buildBody` and Bedrock `buildInput`
    - Only with thinking on; cache mark on the last non-thinking block; Bedrock `ReasoningContent` blocks, skip undecodable base64; other adapters ignore `Blocks`
    - _Requirements: 6.1, 6.2, 6.3, 6.4, 6.6, 6.7_
  - [x] 6.3 Write property test for replay
    - **Property 10: Signed thinking replay preserves blocks**
    - **Validates: Requirements 6.1, 6.2, 6.3, 6.4, 6.6, 6.8**
  - [x] 6.4 Write property test for cross-provider isolation
    - **Property 11: No replay across providers or models**
    - **Validates: Requirements 6.5, 6.7**

- [x] 7. HTTP API and client types
  - [x] 7.1 Add `reasoning_effort` to prompt, command and skill requests
    - `promptEffort` validates before any write (400 via `invalid("body.reasoning_effort", ...)`), resolves capability on the post-switch model, applies `RecordEffort`
    - `schedule.go` uses `LatestReasoningEffort`; resume, compact and recover leave effort empty
    - `Notify` takes `session.Notice`; `SubagentHost.Notify` passes `{source: "subagent", state, session_id}`
    - _Requirements: 2.3, 2.4, 2.5, 2.6, 2.7, 10.12_
  - [x] 7.2 Regenerate client types with `pnpm -C web run clientgen` and fix web type errors
    - _Requirements: 2.1, 10.12_
  - [x] 7.3 Write httpapi example tests (`prompt_effort_test.go`)
    - 400 with no message or Inbox item for invalid values; effort reaches Inbox item and user message; omitted effort defaults; resume, recover, schedule and notify reuse recorded effort
    - _Requirements: 2.3, 2.4, 2.5, 2.7_

- [x] 8. Checkpoint - backend
  - Ensure all tests pass, ask the user if questions arise.

- [x] 9. Composer reasoning effort
  - [x] 9.1 Add `EFFORTS`, `parseEffort`, `effortKey`, `loadEffort`, `saveEffort` to `composer/logic/picks.ts`
    - _Requirements: 1.3, 1.5, 1.6, 1.8_
  - [x] 9.2 Write property test for effort parsing
    - **Property 14: Stored effort parsing is total**
    - **Validates: Requirements 1.5, 1.6**
  - [x] 9.3 Write property test for per-model isolation
    - **Property 15: Saving one model's effort leaves the others alone**
    - **Validates: Requirements 1.3, 1.8**
  - [x] 9.4 Add `selected`, `reasoningCapable`, `effort`, `setEffort` and `EffortPicker` in `composer/options.tsx`; render it in the Composer; add `reasoning_effort` to prompt, command and skill bodies in `session/composer.tsx`
    - _Requirements: 1.1, 1.2, 1.4, 1.7, 2.1, 2.2_
  - [x] 9.5 Write composer unit tests
    - Four options with current checked, hidden for non-capable, same-render update on switch, restore from seeded storage, body field present or absent
    - _Requirements: 1.1, 1.2, 1.4, 1.7, 2.1, 2.2_

- [x] 10. Timeline_Settings_Store
  - [x] 10.1 Create pure functions in `session/logic/timeline-settings.ts`
    - Types, `PRESETS`, `DEFAULT_SETTINGS`, `parseSettings`, `serializeSettings`, `applyPreset`, `detectPreset`, `setPlacement`, `setDetails`, `fromLegacy`, `initialRead`
    - _Requirements: 8.2, 8.3, 8.4, 8.9, 8.10, 9.2, 9.3, 9.4, 9.5, 9.6, 9.7, 9.8, 9.9, 10.4, 11.1, 11.2, 11.3, 11.4, 11.7_
  - [x] 10.2 Write property test: **Property 16: Timeline settings round trip**
    - **Validates: Requirements 8.9**
  - [x] 10.3 Write property test: **Property 17: Total parse with field-level fallback**
    - **Validates: Requirements 8.3, 8.4, 8.10**
  - [x] 10.4 Write property test: **Property 18: Preset apply and detect round trip**
    - **Validates: Requirements 9.7, 9.11**
  - [x] 10.5 Write property test: **Property 19: Preset detection follows the hidden-aware rule**
    - **Validates: Requirements 9.8, 9.9**
  - [x] 10.6 Write property test: **Property 20: Single-field edits are isolated**
    - **Validates: Requirements 10.4**
  - [x] 10.7 Write property test: **Property 25: Legacy migration mapping and precedence**
    - **Validates: Requirements 11.1, 11.2, 11.3, 11.4, 11.7**
  - [x] 10.8 Add the reactive store
    - Signal + `updateTimelineSettings`, swallowed write errors, `storage` listener (`SETTINGS_KEY` or `null` key), first-read migration (write v1, then remove legacy only on success), `data-timeline-width` effect, import in `entry.tsx` before `render`
    - Delete `timeline-prefs.ts`; move imports in `timeline.tsx`, `thought-block.tsx`, `appearance.tsx`; never write the legacy key
    - _Requirements: 8.1, 8.5, 8.6, 8.7, 8.8, 11.5, 11.6, 11.8, 14.2, 14.3_
  - [x] 10.9 Write property test: **Property 26: Migration is idempotent**
    - **Validates: Requirements 11.10**
  - [x] 10.10 Write store unit tests
    - Single key, defaults, throwing storage, same-tab sync, `StorageEvent` new value and `null`, migration order and failure, preset table
    - _Requirements: 8.1, 8.2, 8.5, 8.6, 8.7, 8.8, 9.2, 9.3, 9.4, 9.5, 9.6, 11.5, 11.6, 11.8_

- [x] 11. Row_Builder and Timeline rendering
  - [x] 11.1 Rewrite `session/logic/rows.ts`
    - `categoryOf`, `forcedVisible`, `toRows(parts, detail, ctx)`, `turnRows`, `noticePlacement`; `group` row kind; remove `GROUPABLE`/`STANDALONE`
    - _Requirements: 10.5, 10.6, 10.7, 10.8, 10.9, 10.10, 10.11, 10.12, 10.13, 10.15, 10.16_
  - [x] 11.2 Write property test: **Property 21: Part categories**
    - **Validates: Requirements 10.5, 10.6**
  - [x] 11.3 Write property test: **Property 22: Visibility invariant**
    - **Validates: Requirements 10.6, 10.7, 10.10, 10.11, 10.13, 10.15**
  - [x] 11.4 Write property test: **Property 23: Order and grouping invariant**
    - **Validates: Requirements 10.8, 10.9, 10.16**
  - [x] 11.5 Write property test: **Property 24: Notice placement**
    - **Validates: Requirements 10.12, 10.13**
  - [x] 11.6 Wire the Row_Builder into `timeline.tsx` and `tool-group.tsx`
    - Pass `timelineSettings().detail` and `RowContext` (open permissions and questions); `tool-group` → `group`; drop the thinking-hidden guard; `noticePlacement` for synthetic messages; mixed-run summary rendering children via `PartRow`; provide expansion memory per session view
    - _Requirements: 10.8, 10.9, 10.10, 10.11, 10.12, 11.9_
  - [x] 11.7 Update ThoughtBlock, expansion memory and delta reducer
    - `session/logic/expansion.ts`; ThoughtBlock initial state from thinking Details, redacted label with no body or spinner, `elapsedLabel`, in-progress state; shell/edit renderers take initial state from their Details
    - Ensure `session/logic/deltas.ts` appends `reasoning.delta` by part id and drops unknown ids
    - _Requirements: 5.7, 7.3, 7.4, 7.5, 7.6, 7.8, 10.14, 11.9_
  - [x] 11.8 Write property test: **Property 27: Elapsed thinking label**
    - **Validates: Requirements 7.6**
  - [x] 11.9 Write property test: **Property 28: Reasoning delta reducer** (extend `deltas.property.test.ts`)
    - **Validates: Requirements 7.3, 7.4**
  - [x] 11.10 Write ThoughtBlock unit tests
    - Redacted, in-progress, reload from stored parts, initial state and user toggle kept across Details change and remount
    - _Requirements: 5.7, 7.5, 7.8, 10.14, 11.9_

- [x] 12. Settings_Page Timeline section
  - [x] 12.1 Replace the Thinking section in `settings/appearance.tsx`
    - Preset `Segmented` with derived "Custom" label, per-category Placement and Details (disabled when hidden), "Changed files per turn" switch, Background activity, Timeline width
    - _Requirements: 9.1, 9.9, 9.10, 10.1, 10.2, 10.3, 11.8, 12.1, 13.1, 14.1_
  - [x] 12.2 Write settings page unit tests
    - _Requirements: 9.1, 9.10, 10.1, 10.2, 10.3, 11.8, 12.1, 13.1, 14.1_

- [x] 13. Changed files, background activity, width
  - [x] 13.1 Create `session/changed-files-row.tsx` with `fileRows` helper; render after completed assistant turns in `timeline.tsx` when `showTurnDiffs`
    - Turn-scoped diff load and reload on `session.diff`, nothing for zero files or disabled, file diff / "Binary file" / "No text changes", error with Retry
    - _Requirements: 12.2, 12.3, 12.4, 12.5, 12.6, 12.7_
  - [x] 13.2 Write property test: **Property 29: Changed-files rows list every file**
    - **Validates: Requirements 12.3**
  - [x] 13.3 Write changed-files unit tests
    - _Requirements: 12.2, 12.4, 12.5, 12.6, 12.7_
  - [x] 13.4 Add `align` to `StatusStrip` from `backgroundActivity`; `off` hides only `BackgroundIndicator`
    - _Requirements: 13.2, 13.3, 13.4, 13.5, 13.6_
  - [x] 13.5 Write background activity unit tests
    - _Requirements: 13.2, 13.3, 13.4, 13.5, 13.6_
  - [x] 13.6 Add `--container-session` tokens (560/688/960px) to `styles/app.css`; use `max-w-(--container-session)` for Timeline and Composer in `screen.tsx`
    - _Requirements: 14.4, 14.5, 14.6_
  - [x] 13.7 Write width unit and smoke tests
    - _Requirements: 14.2, 14.3, 14.4, 14.5_

- [x] 14. Final checkpoint - web
  - Ensure typecheck and all tests pass, ask the user if questions arise.

## Notes

- Tasks marked with `*` are optional and can be skipped for a faster MVP.
- Property tests run at least 100 iterations and carry the tag comment `Feature: reasoning-timeline-parity, Property N: ...`.
- Open questions D6 (wrap-up step without reasoning) and D8 (Bedrock capture) from the design are implemented as designed in 5.7 and 3.2.

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1", "2.1", "4.1", "9.1", "10.1"] },
    { "id": 1, "tasks": ["1.2", "1.3", "4.2", "9.2", "9.3", "10.2", "10.3", "10.4", "10.5", "10.6", "10.7", "11.1"] },
    { "id": 2, "tasks": ["1.4", "2.2", "2.3", "2.4", "2.5", "2.6", "9.4", "10.8", "11.2", "11.3", "11.4", "11.5"] },
    { "id": 3, "tasks": ["2.7", "3.1", "3.2", "3.4", "5.1", "9.5", "10.9", "10.10", "11.6", "12.1"] },
    { "id": 4, "tasks": ["3.3", "5.2", "5.3", "5.4", "11.7", "12.2", "13.4", "13.6"] },
    { "id": 5, "tasks": ["5.5", "5.6", "5.7", "11.8", "11.9", "11.10", "13.1", "13.5", "13.7"] },
    { "id": 6, "tasks": ["5.8", "5.9", "6.1", "13.2", "13.3"] },
    { "id": 7, "tasks": ["5.10", "6.2", "7.1"] },
    { "id": 8, "tasks": ["6.3", "6.4", "7.2", "7.3"] }
  ]
}
```
