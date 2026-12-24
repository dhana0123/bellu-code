# OpenCode parity audit: models, providers, reasoning, agent loop, timeline

Status: audit only. This document records how Bellu Code differs from OpenCode. It does not change any code. The fix plan at the end is the proposed order of work, to be agreed before implementation.

Compared trees:

- OpenCode: `opencode-ref/packages` (shallow clone of `sst/opencode`, December 2026). Paths below start at `core/src` or `ai/src`.
- Bellu: `bellu-code-next`. Paths below start at `internal/core`, `cmd/bellu` or `web/packages/app/src`.

Severity:

- **Broken**: the request fails, or the feature cannot be used.
- **Degraded**: it works, but worse than OpenCode (weaker reasoning, wrong limits, lost context).
- **Cosmetic**: display, attribution or accounting only.

## 1. Why the Sonnet 4.6 run looked worse

The screenshot comparison was the same task on Claude Sonnet 4.6, run in both apps. Four causes add up:

1. **Reasoning was rejected and then turned off for the whole turn.** Bellu sends `thinking: {type: "enabled", budget_tokens}` to every Claude model (`provider/reasoning/reasoning.go:37-44`). The API rejected it. `fallbackApplies` (`agent/reasoning.go:76-85`) redid the step without reasoning, and `reasoningOff` keeps it off for the rest of the turn (`agent/turn.go:190-198`, `:336`). OpenCode sends `{type: "adaptive", display: "summarized"}` plus `effort` for Claude 4.6 and later (`core/src/variant.ts:46`, `:339-362`). With adaptive thinking on, Claude writes short reasoning and commentary between tool calls.
2. **A finish row after every step splits the tool groups.** `turn.go:455-457` writes a finish part for every step. `categoryOf` (`session/logic/rows.ts:39-58`) has no case for `finish`, so its placement is always `separate`. It renders "Finished: tool_calls" (`session/part-row.tsx:67-68`) and ends the current tool group. OpenCode does not render step finishes.
3. **The Secure Build prompt asks for a tool chain before any answer.** `agent/prompts/build.txt:21-31` requires seek, findings, sbom and graph calls, and `:34` says "lead with the result". OpenCode's base prompt is 16 lines (`core/src/session/runner/prompt/system.txt`) with no required tool workflow.
4. **No per-model prompt variants.** Bellu has the loader (`agent/context.go:285-297`, `ModelFamily` at `:242-280`) but no `prompts/<name>.<family>.txt` files exist. OpenCode appends or replaces prompts per model family (`core/src/plugin/optimize.ts:19-90`).

Note: `build.txt:35` now contains a "Narrate as you work" line that was added during this investigation. It is uncommitted. The audit suggests it may fragment tool groups further, so it should be reviewed together with item 3 rather than kept by default.

## 2. Catalog (models.dev)

The live models.dev catalog (`https://models.dev/api.json`, fetched 2026-12-23) has 330 providers and 10,761 models. 289 providers use `@ai-sdk/openai-compatible`. Reasoning options appear as `effort` on 6,704 models, `toggle` on 1,826 and `budget_tokens` on 610.

| Field | OpenCode | Bellu | Severity |
|---|---|---|---|
| Provider `npm` (SDK package) | Read; picks the protocol (`core/src/models-dev/v1.ts:82-89`, `:120`) | Not read (`catalog/modelsdev.go:27-30`) | Broken (no routing) |
| Provider `api` (base URL) | Read (`v1.ts:147`) | Not read | Broken (no routing) |
| Provider `env` (key variable names) | Read; becomes an env credential source (`models-dev.ts:393`, `plugin/models-dev.ts:55-62`) | Not read. Only config `providers.<id>.env` plus `XAI_API_KEY` and `AZURE_API_KEY` (`cmd/bellu/keyproviders.go:12-31`) | Degraded |
| Model `provider.npm` / `provider.api` / `shape` overrides | Read (`v1.ts:72-78`, `:115-121`) | Not read | Broken for mixed-API providers |
| `reasoning_options` (toggle, effort values, budget min/max) | Read (`v1.ts:163-183`); drives variants (`variant.ts:13-43`) | Not read; only `reasoning: true` (`modelsdev.go:14`) | Degraded |
| `interleaved` (reasoning field to echo back) | Read; becomes `compatibility.reasoning_field` (`v1.ts:124-149`) | Not read | Broken for DeepSeek/Kimi-style tool loops (see 5.1) |
| `limit.input`, `limit.output`, `limit.context` | Read; used for max tokens (`session/model-request.ts:104-114`) | Read (`catalog.go:35-39`) but output limit never reaches the request (see 5.2) | Degraded |
| `cost` tiers (`context_over_200k`) | Read (`v1.ts:186-205`) | Flat cost only (`catalog.go:42-47`) | Cosmetic |
| `family`, `status` alpha/beta | Kept (`models-dev.ts:853`, `:878`) | Not stored; only `deprecated` filtered (`modelsdev.go:48`) | Cosmetic |

Fetch and cache:

- OpenCode: KV cache with ETag and digest, 5 minute TTL, background refresh, bundled snapshot fallback (`models-dev.ts:1099`, `:1220-1300`).
- Bellu: in-memory only, 5 minute refresh, no ETag (`catalog/catalog.go:258-311`, `:315-358`). The bundled `catalog/models.json` covers 8 providers. Every restart starts from it. Severity: degraded.

## 3. Provider coverage

| Item | OpenCode | Bellu | Severity |
|---|---|---|---|
| How a provider becomes usable | Every catalog provider whose package resolves gets a route (`models-dev.ts:433-504`, `plugin/models-dev.ts:65-72`) | Fixed list: anthropic, openai, google, amazon-bedrock, github-copilot (`provider/all/all.go:16-62`), openrouter and bellu (`cmd/bellu/serve.go:680-716`), xai and azure (`cmd/bellu/keyproviders.go:36-49`), local (`cmd/bellu/localproviders.go:30`) | Broken |
| Unregistered catalog provider (groq, deepseek, mistral, togetherai, fireworks, cerebras, …) | Usable | Listed in catalog but `Resolver.Usable` returns false (`modelpick/resolver.go:97-113`) | Broken |
| Custom OpenAI-compatible provider from config | Supported via config + package | `config.Provider.Endpoint` exists (`config/config.go:310-317`) but is only read for openrouter, xai and azure | Broken |
| Protocol per API | Chat Completions, Responses, Messages, Generate Content, Interactions, Converse, Mistral chat, Cohere chat (`variant.ts:598-610`) | Messages, Responses, Generate Content, Converse, Chat Completions | Degraded |
| Azure | Responses API (`ai/src/provider-packages.generated.ts:107-111`) | Chat Completions via openaicompat (`provider/azure/azure.go:127`) | Degraded |
| xAI | Responses API (`variant.ts` `xai:responses`) | Chat Completions via openaicompat (`provider/xai/xai.go:39`) | Degraded |
| Copilot | Follows the model's API (Chat or Responses) | Chat Completions only (`provider/copilot/copilot.go:6-7`) | Degraded (Responses-only models unreachable) |

## 4. Reasoning mapping

### 4.1 Effort values

- Bellu: `provider.Effort` is `""`, `off`, `low`, `medium`, `high` (`provider/provider.go:60-79`). `Active` is true only for low, medium and high (`reasoning.go:25-31`). `off` sends nothing, so it never actually disables thinking on models that think by default.
- OpenCode: values come from `reasoning_options` per model. Protocols add `none`, `minimal`, `xhigh`, `max` and `persistent` where the API takes them (`variant.ts:119-136`, `:339-362`).
- UI: Bellu shows the same four levels for every reasoning model (`session/composer.tsx:134-135`, `:285-286`). OpenCode shows the model's own list.

### 4.2 Per protocol

| Protocol | OpenCode request | Bellu request | Bellu result |
|---|---|---|---|
| Anthropic Messages, Claude 4.6+ (incl. 5.x) | `thinking: {type: adaptive, display: summarized}` + `output_config.effort`; defaults low/medium/high/max (4.6) or + xhigh (later) (`variant.ts:339-352`; `ai/src/protocols/anthropic-messages.ts:955-994`) | `thinking: {type: enabled, budget_tokens: 2048/8192/24576}` (`reasoning.go:37-44`, `anthropic/anthropic.go:204-214`). Never sends `output_config` | **Broken**: rejected, then reasoning off for the turn |
| Anthropic Messages, Claude 3.7 and 4.0–4.5 (except Opus 4.5) | `thinking: enabled` + budget (high/max from limits, 32k ceiling) (`variant.ts:344`, `:71-83`) | `enabled` + smaller fixed budgets | Works, smaller budgets |
| Anthropic Messages, Opus 4.5 | Manual budget 16000 + `effort` (`variant.ts:341-345`) | `enabled` + budget, no effort | Degraded |
| Anthropic, `none` | `thinking: {type: disabled}`; dropped for always-thinking models (`variant.ts:347-350`) | Nothing sent | Degraded |
| Bedrock Converse, Claude | `additionalModelRequestFields: {thinking: adaptive (4.6+ only), output_config: {effort}}` (`variant.ts:440-469`) | `reasoning.Bedrock` writes `thinking: enabled` first (`bedrock/bedrock.go:557`), so the adaptive branch at `:564` never runs; `effortFields` only runs from caller `Options["effort"]` (`:531`, `:571-575`); 5.1+ gets `type: enabled` + `block_binding` (`:877-886`) | **Broken** on 4.6+ (same as direct Anthropic) |
| Bedrock Converse, non-Claude (Nova 2, gpt-oss, openai.*, xai.*) | `reasoningConfig` / `reasoning_effort` / `reasoning.effort` per family (`variant.ts:446-454`) | `reasoning.Bedrock` returns nil for non-Claude (`reasoning.go:79-84`) | Degraded: no reasoning control |
| Gemini Generate Content, effort models (Gemini 3) | `thinkingConfig: {includeThoughts, thinkingLevel}` (`variant.ts:411-416`) | `thinkingConfig: {includeThoughts, thinkingBudget}` always (`reasoning.go:65-75`) | Degraded |
| Gemini, toggle models (2.5) | Off: `thinkingBudget: 0`; on: `-1` (dynamic) (`variant.ts:417-421`) | Off sends nothing, so 2.5 keeps thinking | Degraded |
| OpenAI Responses | `reasoningEffort` + summary auto + encrypted content; values none/minimal/low/medium/high/xhigh (`variant.ts:119-131`) | `reasoning: {effort, summary: auto}` + encrypted content (`openai/openai.go:175-206`) | Works for low–high; no none/minimal/xhigh |
| OpenAI Chat / Mistral | `reasoning_effort` (`variant.ts:107-112`) | `reasoning_effort` (`openaicompat.go:200-203`) | Parity for low–high |
| OpenRouter | `reasoning: {effort}` / `{enabled}` / `{max_tokens}` (`variant.ts:429-438`) | `reasoning_effort` via openaicompat | Degraded (no toggle or budget; Claude/Gemini behind OpenRouter get only an effort string) |
| DeepSeek | `reasoning_effort` + `thinking: {type: enabled/disabled}` (`variant.ts:170-181`) | Not reachable (no adapter); via local/compat only `reasoning_effort` | Broken (no adapter) |
| Moonshot/Kimi, Z.ai/GLM, Alibaba/Qwen, MiniMax, Cohere, NVIDIA, Vertex MaaS, Vercel, Cloudflare, SAP, Venice, Baseten, DeepInfra, GitLab | Own dialects (`variant.ts:183-337`, `:364-409`, `:471-596`) | No adapter | Broken (no adapter) |

### 4.3 Per-turn effort updates

- OpenCode changes effort mid-conversation with a system message carrying `output_config` on Claude Opus 5+ and Claude 5.1+, and on GPT-6+ Responses, so the prompt cache survives (`ai/src/effort-updates.ts:1-26`, `anthropic-messages.ts:796`, `:904-913`).
- Bellu re-sends the top-level reasoning field each step (`turn.go:336`). Changing effort mid-session changes the request prefix. Severity: degraded (cache misses).

### 4.4 When the API rejects reasoning

- Bellu: one redo without reasoning, a notice, and reasoning stays off for the turn (`agent/reasoning.go:76-85`, `turn.go:190-198`). Non-Claude Bedrock models never set `ReasoningSent`, so the fallback cannot apply to them.
- OpenCode: no general "turn reasoning off" path. It only recovers from an invalid thinking signature by dropping unsigned thinking (`core/src/session/runner/step.ts:273-285`).
- With correct mapping this fallback should rarely run. It is useful as a safety net and should stay, but it hid the real bug here.

## 5. Request shaping and stream handling

### 5.1 Reasoning replay on OpenAI-compatible APIs — Broken

- OpenCode parses `reasoning_content`, `reasoning`, `reasoning_text` and `reasoning_details`, and sends the right one back on the next request according to the catalog `interleaved` field (`ai/src/protocols/openai-chat.ts:584-617`, `:1120-1135`; OpenRouter details at `ai/src/providers/openrouter.ts:116-130`).
- Bellu parses `reasoning_content` and `reasoning` (`openaicompat.go:485-489`) but not `reasoning_details`. `wireMessage` has no reasoning field (`openaicompat.go:168-173`), so nothing is replayed.
- Effect: DeepSeek reasoner, Kimi and GLM tool loops can be rejected or lose their reasoning. OpenRouter loses encrypted reasoning continuity.

### 5.2 Max output tokens — Degraded

- OpenCode: `outputLimit` uses the catalog output limit (fallback 32k, cap 256k), fitted to the room the prompt leaves in the context window, floor 1024 (`session/model-request.ts:59-114`, applied at `:509-511`).
- Bellu: `PromptInput.MaxOut` (`agent/runner.go:107`) is never set for main turns; only titles, compaction and summaries set it (`agent/titles.go:131`, `compaction.go:431`, `summary.go:58`). `OutputLimit` is resolved (`turn.go:142`) but unused for this. Anthropic falls back to a fixed 32000 (`anthropic.go:32-33`, `:387-393`). OpenAI, Google and openaicompat send no limit.
- Effect: models with output limits under 32k can be rejected on Anthropic-compatible hosts; others fall back to server defaults, which can be small. The Anthropic thinking budget is fitted against 32000, not the model's limit.
- Related: OpenCode honours `max_tokens_field` from the catalog (`models-dev.ts:506-509`). Bellu always writes `max_tokens`.

### 5.3 Tool schemas and tool call ids — Degraded

- Gemini: OpenCode normalizes schemas (drops `required` entries without a property, converts tuples, cuts recursive `$ref`) (`ai/src/utils/gemini-json-schema.ts:6-77`). Bellu sends the raw schema (`google/google.go:304-308`). MCP tools with such schemas can fail with 400.
- Tool call ids: OpenCode rewrites ids for Mistral (9 alphanumeric chars), Claude-via-compat and OpenAI (40 chars) (`openai-chat.ts:704-716`). Bellu rewrites only on Bedrock and Anthropic (`bedrock.go:394-442`, `anthropic.go:186`).
- Mistral also needs an assistant message after a tool result and no two user messages in a row; OpenCode handles this (`openai-chat.ts:718-736`). Bellu does not.

### 5.4 Tool results with images — Degraded

- OpenCode sends images from tool results as attachments (`openai-chat.ts:635-660`).
- Bellu sends tool results as text only (`openaicompat.go:239`, `openai/openai.go:229`, `bedrock.go:603-614`, `agent/request.go:386-401`).

### 5.5 Smaller items

| Item | OpenCode | Bellu | Severity |
|---|---|---|---|
| Bedrock cache TTL | Drops `1h` on models that can't use it (`ai/src/utils/bedrock-cache.ts:37-47`) | Sends the TTL as given (`bedrock.go:771-772`) | Degraded |
| Google cache-read tokens | Read `cachedContentTokenCount` (`ai/src/protocols/gemini.ts:477`) | Not read (`google.go:368-464`) | Cosmetic (cost) |
| Quota vs rate limit errors | Split (`ai/src/provider-error.ts:165-316`) | Not split (`provider/errors.go`, `overflow.go`) | Cosmetic |
| OpenRouter attribution | `HTTP-Referer` + `X-Title` + User-Agent | `X-Title` only (`provider/openrouter/openrouter.go:34`) | Cosmetic |
| Prompt caching breakpoints, thinking signature replay, stream usage, stop reasons, retry-after, idle timeout | — | — | Parity |

## 6. Agent loop and prompts

| Item | OpenCode | Bellu | Severity |
|---|---|---|---|
| Base prompt | 16 lines, harness rules only (`session/runner/prompt/system.txt`) | 38 lines incl. 11-line required security workflow (`agent/prompts/build.txt`) | Degraded (more tool calls before any text) |
| Per-model prompt | GPT (4 files, override), Claude (append), Kimi, Meta, Trinity (`plugin/optimize.ts`) | Loader exists, no variant files, override only (`agent/context.go:285-297`) | Degraded |
| Tool guidance | In the base prompt; includes "don't chain `echo` separators" (`session/system-prompt.ts:19-38`) | Separate "Tool notes" block (`agent/context.go:299-341`); no shell-noise rule | Cosmetic |
| Output limit reached | Synthetic "continue, don't recap" message; fails after 3 in a row (`session/runner/llm.ts:50-51`, `:478-505`) | Synthetic split message; fails after `MaxLengthInRow` (`agent/continuation.go:35-41`, `turn.go:229-245`) | Parity |
| Empty response | Synthetic "produce a visible response" (`llm.ts:53`, `:506+`) | Not found | Degraded |
| Last step | Assistant message "This is your last step…" (`llm.ts:48`, `:369-378`) | Prefill + `tool_choice: none` + reasoning off (`turn.go:328-336`) | Parity (Bellu drops thinking on that step) |
| Retries | 10, 2s→10s, jitter, retry-after ≤15 min (`session/model-retry.ts:11-72`) | Same values (`agent/retry.go:15-134`) | Parity |
| Compaction | Auto + background precompute + overflow (`llm.ts:333`, `:348`, `:426-429`) | Pre-request + one overflow per step (`turn.go:168-187`, `:305`) | Parity (no precompute) |
| Environment and date | `<env>` block + date (`instructions/builtins.ts:25-106`) | Same entries, diffed per step (`agent/context.go:153-240`) | Parity |

## 7. Timeline UI

| Item | OpenCode | Bellu | Severity |
|---|---|---|---|
| Step finish | Not rendered | "Finished: <reason>" row after every step, always visible, ends the tool group (`part-row.tsx:67-68`, `rows.ts:39-58`, `:104`) | Degraded (main visual noise) |
| Tool grouping | "Used / Explored" activity summaries (`ui/src/i18n/en.ts:137`, `:180-183`) | Adjacent exploration tools form one "Explored: …" group; Low verbosity wraps runs in an activity row (`session/logic/rows.ts`). See "Timeline layout vs OpenCode" below | Parity, with the listed differences |
| Reasoning display | "Thinking - <topic>" heading (`ui/src/i18n/en.ts:142-143`) | "Thinking…" while streaming, then the title or "Thought" plus duration; open or collapsed by the Thinking setting (`session/tools/thought-block.tsx`). See the layout table below | Parity, default is `hide` |
| Reasoning-off notice | — | One-line notice (`part-row.tsx:32-41`) | Fine; should become rare |

### 7.1 Timeline layout vs OpenCode

Sources: Bellu `web/packages/app/src/session/logic/rows.ts` and `logic/timeline-settings.ts`; OpenCode `packages/tui/src/routes/session/grouping/session.ts`, `index.tsx` and `message-parts.tsx`.

| Rule | Status | Reason or note |
|---|---|---|
| Settings: Thinking `show`/`hide`, Grouping `auto`/`none`, Verbosity `low`/`medium`/`high` | Same | Same three settings and values. |
| Default Thinking | Same | `hide` in both (`logic/timeline-settings.ts`). |
| Default Grouping | Same | `auto` in both. |
| Default Verbosity | Same | `low` in both. |
| Text, attachments, compaction and finish parts are never grouped | Same | They are standalone parts: each is its own row and closes the open group. |
| Exploration set | Different | OpenCode uses `read`, `glob`, `grep`, `webfetch`, `websearch`. Bellu adds `list` and `seek` because they are read-only lookups of the same kind. |
| Grouping label and counting | Same | "Exploring: " while a tool is pending or running, "Explored: " when done. Counts are in order of first appearance. `grep`, `glob`, `websearch` count as search and `webfetch` as fetch. Bellu also counts `seek` as search. |
| Grouping `none` | Same | Each exploration tool is its own row. |
| Single exploration tool | Same | In `auto` it is still a group of one. |
| Low activity summary | Same | One row wraps each run of tools, thoughts and notices. The label counts finished items (commands, edits, thoughts, reads, tools, notices). A busy label shows while nothing has finished. The row is closed unless the user opens it. |
| Medium rows | Same | No activity row. Thoughts and non-exploration tools are own rows. Exploration groups are closed unless opened. |
| High expansion | Same | Same rows as Medium. Exploration groups are open unless closed. |
| Thinking hide and show | Same | `show` renders a thought open, `hide` as a one-line header. A click toggles it and the choice is remembered. |
| Thought header | Same | "Thinking…" while streaming, then the title (first bold line) or "Thought" with the duration. "Redacted thinking" for redacted parts. A finished thought with no text has no row. Header colors are Bellu's, see the tool table. |
| Forced-visible parts | Different | OpenCode lets a closed group hide its parts. Bellu pins failed tools, tools awaiting permission, tools with an open question or permission request, error notices and unfinished compactions below the closed header, so a user never misses something that needs attention. A failed-count badge shows on the header. |
| Finish rows | Same | A finish with reason `tool_calls` is hidden and does not end a group. Other finish and compaction parts are their own rows. |
| Subagent and notice parts | Same | Subagent tools and notices are own rows at Medium and High, and nested in the activity row at Low. A synthetic notice message is its own row. Notices that must stay visible are covered by the forced-visible row. |
| Turn spanning messages | Same | Rows are built over the parts of all messages in a turn, so a group can span messages. |
| Changed files per turn | Different | Bellu-only. OpenCode has no per-turn changed-files list. Off by default. |
| Background activity | Different | Bellu-only. Position setting (`off`, `left`, `center`, `right`) for the background activity strip. |
| Timeline width | Different | Bellu-only. The terminal sets OpenCode's width. The web timeline has `focused`, `comfortable` and `wide`. |

### 7.2 Tool display vs OpenCode

Sources: Bellu `session/logic/shell-display.ts`, `logic/tool-display.ts` and `tools/*.tsx`; OpenCode `util/collapse-tool-output.ts`, `util/tool-display.ts` and `routes/session/index.tsx`. Bellu keeps its own cards, spinners, `ToolErrorCard`, diff viewer and theme tokens, and changes only text, labels, caps and color roles.

| Rule | Status | Reason or note |
|---|---|---|
| Shell command line in base text color, `$ ` prefix | Same | The prefix is omitted while the tool runs and a spinner replaces it. |
| Workdir prefix `cd <workdir> && ` | Same | Added when the workdir is set and is not ".". |
| Permission color | Same | Spinner, command and header use the warning color while awaiting permission. |
| ANSI strip and muted output | Same | Output has ANSI sequences stripped, is trimmed, and is shown in the muted color. |
| ANSI color spans, exit badge, elapsed badge, Follow output | Different | Bellu's old shell card had these. They were removed to match OpenCode, which has none of them. |
| 10-line cap and tail collapse | Same | Command is limited to 2 lines. Output keeps its last lines after an `(N earlier lines)` label. |
| Character cap | Same | The cap comes from the measured card width (`logic/shell-measure.ts`, `tools/shell-renderer.tsx`) divided by the monospace character width, as OpenCode does with the terminal width. Characters are counted per code point, not per terminal cell. |
| Expand on click | Same | A collapsed card that overflows, or a background shell, expands on click and collapses on a second click. |
| "Writing command…" | Same | Spinner while streaming, muted text when not running. |
| Background badge | Same | Output is hidden until the card is expanded. |
| Background shell output polling | Same | While an expanded background shell runs, the card polls `/api/shell/{id}/output` every second (`logic/shell-output.ts`), shows Stop, and drains once after the shell exits. The `[earlier output omitted]` marker is kept. The Bellu routes are under `/api`. The shell tool has OpenCode's `background` input and moves a command that passes its timeout to the background (`internal/core/tool/shell.go`, `internal/core/shell`). |
| Stopped shell | Same | The message without the notice is muted output and the notice is the error. |
| Failed shell and failed tools | Same | The error shows after a click (`tools/inline-row.tsx`, `errorView` in `tools/tool-format.ts`). A failed tool pinned in a closed group shows as a collapsed danger row. |
| Inline row label and icon | Same | Icon, label and main argument in muted color, using the same labels as OpenCode (`Read`, `Glob`, `Grep`, `WebFetch`, `Web Search`, `Skill`, `Write`, `Asked N questions`, generic `[key=value]`). `bash`, `task` and `apply_patch` map to `shell`, `subagent` and `patch`. |
| Inline path | Different | OpenCode formats paths relative to the working directory. Bellu shows the path as the tool reported it (`displayPath` is the identity). |
| `list` and `seek` rows | Different | OpenCode has no display for them. They use the generic row. |
| Pending text | Same | "Reading file…", "Finding files…", "Searching content…" and so on, with a spinner. |
| Failed and denied colors | Same | Failed is the error color. Denied is muted with a strikethrough and never the error color. |
| Write, edit and patch headers | Same | `# Wrote <path>`, `← Edit <path>`, `# Preparing edit…`, `# Created`, `# Deleted`, `← Patched`, `Patching`, `# Patch failed`. |
| Line numbers | Same | Written content has line numbers in muted color. |
| Patch `+`/`-` line counts | Different | OpenCode shows counts for a file without hunks. The Go patch tool reports only the change type and file, so Bellu has no counts to show. |
| Subagent label and icon | Same | `<Agent> Subagent — <description>`, with model and cost when known, or `Continue subagent — …`. Icons `│`, `↳`, `✓`. |
| Questions | Same | `# Questions`, question muted, answer in base color, `(no answer)` when empty. |
| Todos | Same | Markers `[✓]`, `[•]`, `[-]`, `[ ]`. In-progress uses the warning color. |
| Cancelled todo color | Different | OpenCode uses a faint text color that Bellu's theme lacks. Bellu uses `muted-foreground` at reduced opacity with a strikethrough. |
| Thought header colors | Different | This spec did not change them. They stay Bellu's muted colors. |
| Spinners and card chrome | Different | Bellu keeps its own spinners and cards instead of the terminal spinner and box borders. |
| Color-role mapping | Same | Roles map to existing Bellu theme tokens. No theme color was added and none is hardcoded. |

## 8. Ranked gap list

| Rank | Gap | Section | Severity |
|---|---|---|---|
| 1 | Claude 4.6+ gets manual thinking; rejected, then reasoning off (Anthropic and Bedrock) | 4.2 | Broken |
| 2 | Only ~10 hard-coded providers usable; `npm`, `api`, `env` not read | 2, 3 | Broken |
| 3 | No reasoning replay on OpenAI-compatible APIs; `reasoning_details` not parsed; `interleaved` not read | 5.1 | Broken |
| 4 | Finish row after every step splits tool groups | 7 | Degraded |
| 5 | Max output tokens never derived from the catalog or the remaining context | 5.2 | Degraded |
| 6 | One reasoning format per provider; `reasoning_options` ignored; fixed effort list in the UI; `off` never disables | 4.1, 4.2 | Degraded |
| 7 | Prompt: required security tool chain, no model-family variants | 6 | Degraded |
| 8 | Gemini: budget instead of `thinkingLevel`; no schema normalizer | 4.2, 5.3 | Degraded |
| 9 | Non-Claude Bedrock reasoning; OpenRouter `reasoning` object; Azure/xAI/Copilot on Chat instead of Responses | 3, 4.2 | Degraded |
| 10 | Tool-call id rewriting and message rules for Mistral and others | 5.3 | Degraded |
| 11 | Tool-result images, empty-response continuation, catalog disk cache, per-turn effort updates | 2, 4.3, 5.4, 6 | Degraded |
| 12 | Cost tiers, Google cache reads, Bedrock TTL check, OpenRouter headers, quota errors, reasoning topic | 2, 5.5, 7 | Cosmetic |

## 9. Proposed fix plan

Each phase is independently shippable and testable. Golden request-body tests per protocol and model family should come with each phase, compared against what OpenCode's `variant.ts` produces for the same model.

**Phase A: stop the visible damage (gaps 1, 4)**

1. Claude version rule in `provider/reasoning`: adaptive + `display: summarized` + `output_config.effort` for 4.6+, manual budget for 3.7 and 4.0–4.5, except Opus 4.5, which gets budget + effort. Apply in `anthropic.go` and in `bedrock.go` (remove the dead adaptive branch ordering).
2. Hide `finish` parts with reason `tool_calls` (or give `finish` a category that defaults to hidden) so tool groups are not split.

**Phase B: catalog-driven model data (gaps 2, 6, 3 partly)**

1. Read provider `npm`, `api`, `env` and model `reasoning_options`, `interleaved`, `provider.{npm,api,shape}`, `family`, `status` in `catalog/modelsdev.go`; carry them on `catalog.Model`.
2. Use the catalog `env` names as a credential fallback.
3. Expose each model's effort list to the composer instead of the fixed four levels; add `none`, `minimal`, `xhigh`, `max` to `provider.Effort`.

**Phase C: route every catalog provider (gap 2)**

1. A protocol registry keyed by `npm`: `@ai-sdk/anthropic` → anthropic adapter, `@ai-sdk/openai` → responses, `@ai-sdk/google` → google, `@ai-sdk/amazon-bedrock` → bedrock, `@ai-sdk/openai-compatible` and the other chat SDKs (groq, deepseek, mistral, togetherai, cerebras, deepinfra, xai, …) → openaicompat with the catalog `api` URL.
2. Generic custom OpenAI-compatible provider from config `providers.<id>.endpoint`.
3. Providers with custom SDKs (watsonx, SAP, GitLab, Venice, …) stay out of scope unless asked.

**Phase D: reasoning resolver (gaps 6, 8, 9)**

Port `variant.ts` to Go as one resolver taking protocol, provider id, model id and `reasoning_options`, returning request options. Covers Anthropic, Bedrock (Claude and non-Claude), Gemini (`thinkingLevel` vs budget, toggle 0/-1), OpenAI Responses, Chat, OpenRouter, DeepSeek, Moonshot, Z.ai, Alibaba, MiniMax, Cohere and the compat fallback. Replaces the per-provider functions in `reasoning.go`.

**Phase E: request shaping (gaps 3, 5, 8, 10, 11)**

1. Reasoning replay on openaicompat per `interleaved` / observed field, plus `reasoning_details`.
2. `MaxOut` for main turns from `outputLimit` (catalog output, fitted to remaining context), plus `max_tokens_field`.
3. Gemini schema normalizer; tool-call id rewriting for Mistral/OpenAI/Claude-via-compat; Mistral message rules.
4. Tool-result images; empty-response continuation.

**Phase F: prompts and polish (gaps 7, 12)**

1. Decide on the Secure Build workflow scope (always vs only for security-sensitive edits) and the narration line.
2. Add model-family prompt variants with an append mode.
3. Cosmetic items from gap 12.

**Verification**

- Golden request bodies per protocol and model family.
- Live smoke test with a short tool-using prompt on Claude 4.5 and 4.6, Gemini 2.5 and 3, a GPT-5-class model, DeepSeek and one openai-compatible host. Pass criteria: no reasoning-off notice, text between tool calls, no "Finished: tool_calls" rows. Needs API keys for the chosen providers.

## 10. Open questions

1. Scope of "all models": every models.dev provider, or native SDKs plus everything OpenAI-compatible (covers about 310 of 330)?
2. Should the Secure Build security workflow run on every edit, or only on security-sensitive code?
3. Keep or remove the uncommitted narration line in `build.txt:35`?
4. Which provider keys are available for the live smoke test?
5. Should this become a Kiro spec under `.kiro/specs/` (requirements, design, tasks) before Phase A starts?

## 11. Gap status after the adaptive-model-layer and opencode-parity-gaps specs

Closed by the adaptive-model-layer spec (gaps 1 to 4, 6, 8, 9 and part of 3, 5): adaptive Claude reasoning, catalog-driven routing for every models.dev provider, the reasoning resolver, reasoning replay, finish rows, max output tokens and Gemini schema normalizing.

Closed by the opencode-parity-gaps spec:

| Item | Gap | Status |
|---|---|---|
| Catalog (`npm`, `api`, `env`, `reasoning_options`, `interleaved`, overrides) | 2, 6 | Closed |
| Provider routing (all catalog providers, custom endpoints) | 2 | Closed |
| Reasoning mapping per protocol | 1, 6, 8, 9 | Closed |
| Prompts (per-family variants, Secure Build scope) | 7 | Closed |
| Empty response continuation | 11 | Closed |
| Media recovery | 11 | Closed |
| Tool-result images | 11 | Closed |
| Responses routing (Azure, xAI, Copilot) | 9 | Closed |
| Quota vs rate-limit errors | 12 | Closed |
| Google cache-read tokens | 12 | Closed |
| Bedrock cache TTL | 12 | Closed |
| OpenRouter headers | 12 | Closed |
| Per-turn effort updates | 11 | Closed |
| Cost tiers (`context_over_200k`) | 12 | Closed |
| Catalog disk cache | 11 | Closed |
| Compaction precompute | 6 | Closed |
| Reasoning thought topic | 12 | Closed |
| Last step | 6 | Closed with a documented difference (below) |

Verified 2026-12-23: `go build ./...`, `go vet`, `go test ./internal/core/... ./cmd/bellu/... ./tools/...`, and `vitest --run` plus `tsc` in `web/packages/app` all pass.

Last step: OpenCode sends an assistant prefill ("This is your last step…"). Anthropic rejects extended thinking together with an assistant prefill, so on Anthropic the last step keeps reasoning off. Bellu does the same, which matches OpenCode's effective behaviour. Other protocols keep reasoning on.

## 12. Live differential results

Harness: `go run ./tools/liveparity`. It runs the same prompt through OpenCode (oracle, `tools/liveparity/oracle/run.ts`) and through Bellu, and diffs the request shape per case.

- Date: 2026-12-23
- Result: **skipped: no keys**. None of `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `DEEPSEEK_API_KEY`, `GROQ_API_KEY`, `OPENROUTER_API_KEY` was set. The harness exited 0.
- Diff table: empty, since no case ran. Mismatches: none found, none open.

Skipped cases (default set):

| Case | Reason |
|---|---|
| anthropic/claude-sonnet-4-6 | no ANTHROPIC_API_KEY |
| anthropic/claude-sonnet-5 | no ANTHROPIC_API_KEY |
| openai/gpt-5.4 | no OPENAI_API_KEY |
| google/gemini-2.5-flash-lite#high | no GEMINI_API_KEY |
| google/gemini-3.1-pro-preview | no GEMINI_API_KEY |
| deepseek/deepseek-v4-pro#high | no DEEPSEEK_API_KEY |
| groq/openai/gpt-oss-120b | no GROQ_API_KEY |
| openrouter/anthropic/claude-sonnet-4.6 | no OPENROUTER_API_KEY |

To run it:

```
ANTHROPIC_API_KEY=... go run ./tools/liveparity
ANTHROPIC_API_KEY=... OPENAI_API_KEY=... go run ./tools/liveparity --cases anthropic/claude-sonnet-4-6,openai/gpt-5.4
```

`--cases` takes a comma separated `provider/model` list and replaces the default set. Cases without a key are skipped and listed, so a partial set of keys still runs. Paste the redacted report here and, for each Mismatch, fix it in the owning slice with a test or list it as open with a reason.

### Offline differential results (fake provider)

- Date: 2026-12-24
- Command: `go run ./tools/liveparity --fake` (default cases; OpenCode fetched the models.dev catalog over the network, no provider keys; both sides talk to the scripted local provider, so only request shapes are compared, not model behavior).
- Result: 8 ran, 0 skipped, 4 mismatches, all on one case. Exit code 1.

Harness fixes made while getting the first run to complete:
- Bellu stalled after its first `read` call. Cause: Bellu asks before reading by default and nobody answers the ask in a harness run, while OpenCode runs with `--auto`. The harness config now sets `permissions.read = allow` for Bellu. Bellu itself is correct.
- Both sides now run at the same named effort (`--effort`, default `medium`, per-case override such as `#high`) so the comparison is apples to apples. Bellu defaults to medium effort when a prompt names none, while OpenCode sends no reasoning without a variant. That default difference is intentional and stays. Cases whose model lacks `medium` in OpenCode (gemini-2.5-flash-lite, deepseek-v4-pro) run at `high`.
- `google/gemini-2.5-flash` is deprecated in models.dev and OpenCode refuses it, so the default case is `gemini-2.5-flash-lite#high`.

Report:

```
mode: fake provider (request-shape parity only)
case anthropic/claude-sonnet-4-6
  SEVERITY  FIELD                 OPENCODE                                                                          BELLU
  note      tool schema question  keys=additionalProperties,properties,required,type props=questions:array          keys=properties,required,type props=questions:array
  note      tool schema skill     keys=additionalProperties,properties,required,type props=id:string                keys=properties,required,type props=name:string
  note      tool schema subagent  keys=additionalProperties,properties,required,type props=agent:string,descrip...  keys=properties,required,type props=agent:string,background:boolean,descripti...
  note      tool names            cancel,execute,question,skill,subagent                                            artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
case anthropic/claude-sonnet-5
  SEVERITY  FIELD                 OPENCODE                                                                          BELLU
  note      tool schema question  keys=additionalProperties,properties,required,type props=questions:array          keys=properties,required,type props=questions:array
  note      tool schema skill     keys=additionalProperties,properties,required,type props=id:string                keys=properties,required,type props=name:string
  note      tool schema subagent  keys=additionalProperties,properties,required,type props=agent:string,descrip...  keys=properties,required,type props=agent:string,background:boolean,descripti...
  note      tool names            cancel,execute,question,skill,subagent                                            artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
case openai/gpt-5.4
  SEVERITY  FIELD                 OPENCODE                                                                          BELLU
  note      tool schema envelope  description,format,name,parameters,strict,type                                    description,name,parameters,strict,type
  note      tool schema question  keys=additionalProperties,properties,required,type props=questions:array          keys=properties,required,type props=questions:array
  note      tool schema skill     keys=additionalProperties,properties,required,type props=id:string                keys=properties,required,type props=name:string
  note      tool schema subagent  keys=additionalProperties,properties,required,type props=agent:string,descrip...  keys=properties,required,type props=agent:string,background:boolean,descripti...
  note      tool names            cancel,execute,question,skill,subagent                                            artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
case google/gemini-2.5-flash-lite#high
  SEVERITY  FIELD           OPENCODE                                BELLU
  note      tool names      cancel,execute,question,skill,subagent  artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
  note      finish reasons  stop,stop,stop,stop                     stop,stop,stop
case google/gemini-3.1-pro-preview
  SEVERITY  FIELD                            OPENCODE                                                                          BELLU
  mismatch  generationConfig.thinkingConfig  absent                                                                            {"includeThoughts":true,"thinkingLevel":"medium"}
  mismatch  max-token field                  none                                                                              generationConfig.maxOutputTokens
  mismatch  max-token value class            none                                                                              large (>32768)
  note      tool schema envelope             none                                                                              description,name,parametersJsonSchema
  note      tool names                       none                                                                              artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
  note      replayed reasoning               n/a                                                                               yes
  mismatch  acceptance                       no request                                                                        accepted (200)
  note      text between tool calls          n/a                                                                               yes
  note      tool calls                       none                                                                              read,read
  note      finish reasons                   none                                                                              stop,stop,stop
  note      oracle error event               {"type":"error","timestamp":1798096744973,"sessionID":"ses_d591519b1ffeMeq28i...  -
case deepseek/deepseek-v4-pro#high
  SEVERITY  FIELD                 OPENCODE                                                                          BELLU
  note      tool schema envelope  description,name,parameters,strict                                                description,name,parameters
  note      tool schema question  keys=additionalProperties,properties,required,type props=questions:array          keys=properties,required,type props=questions:array
  note      tool schema skill     keys=additionalProperties,properties,required,type props=id:string                keys=properties,required,type props=name:string
  note      tool schema subagent  keys=additionalProperties,properties,required,type props=agent:string,descrip...  keys=properties,required,type props=agent:string,background:boolean,descripti...
  note      tool names            cancel,execute,question,skill,subagent                                            artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
case groq/openai/gpt-oss-120b
  SEVERITY  FIELD                 OPENCODE                                                                          BELLU
  note      tool schema question  keys=additionalProperties,properties,required,type props=questions:array          keys=properties,required,type props=questions:array
  note      tool schema skill     keys=additionalProperties,properties,required,type props=id:string                keys=properties,required,type props=name:string
  note      tool schema subagent  keys=additionalProperties,properties,required,type props=agent:string,descrip...  keys=properties,required,type props=agent:string,background:boolean,descripti...
  note      tool names            cancel,execute,question,skill,subagent                                            artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
case openrouter/anthropic/claude-sonnet-4.6
  SEVERITY  FIELD                 OPENCODE                                                                          BELLU
  note      tool schema envelope  description,name,parameters,strict                                                description,name,parameters
  note      tool schema question  keys=additionalProperties,properties,required,type props=questions:array          keys=properties,required,type props=questions:array
  note      tool schema skill     keys=additionalProperties,properties,required,type props=id:string                keys=properties,required,type props=name:string
  note      tool schema subagent  keys=additionalProperties,properties,required,type props=agent:string,descrip...  keys=properties,required,type props=agent:string,background:boolean,descripti...
  note      tool names            cancel,execute,question,skill,subagent                                            artifact,edit,findings,glob,graph,grep,list,patch,question,read,sbom,schedule...
summary: 8 ran, 0 skipped, 4 mismatches
```

Mismatches and resolution:

| Case | Field | Resolution |
|---|---|---|
| openai/gpt-5.4 | `max_output_tokens` sent by Bellu, none by OpenCode | Fixed. OpenCode drops the output limit for OpenAI (`core/src/plugin/provider/openai.ts:347-351`: the ChatGPT backend rejects it and OpenAI counts it against rate limits). The agent turn no longer sets the default `MaxOut` for provider `openai` (`agent/turn.go`); test `TestTurnOmitsMaxOutForOpenAI`. After the fix the case shows no mismatch. |
| google/gemini-3.1-pro-preview | `thinkingConfig`, `maxOutputTokens`, acceptance | Open, OpenCode side. OpenCode sends Gemini 3 models to the Interactions API (`POST /v1beta/interactions`), which the fake provider does not implement, so OpenCode produced no request (`acceptance: no request`, 404 `no route`) and every Bellu field shows as a mismatch against `absent`. Bellu uses `generateContent` with `thinkingLevel: medium`, which is the correct shape for that endpoint. Comparing needs a fake Interactions endpoint, and even then the two sides use different APIs. To be checked in a live run. |

Notes (not mismatches) in the report: the tool sets differ because OpenCode's run exposes `cancel, execute, question, skill, subagent` and Bellu its own tool set; `question`, `skill` and `subagent` schemas differ in strictness and parameter names by design.
