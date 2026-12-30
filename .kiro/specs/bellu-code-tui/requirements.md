# Requirements Document

## Introduction

Bellu Code ships a Go core (`internal/core`, served by `bellu serve` over an HTTP API under `/api` with a Server-Sent Events stream at `/api/event`) and a web app (`web/packages/app`). This feature adds a terminal user interface (TUI), started with `bellu tui`, that gives terminal users the same agent experience as the web app.

The TUI has two parity targets:

1. **Feature parity with the reference TUI.** The reference TUI is the open-source terminal coding-agent interface the Bellu Code team uses as a benchmark. It provides a full-screen session view, a prompt editor, a command palette, dialogs for models, agents, sessions and themes, inline tool output, permission and question prompts, and a leader-key shortcut scheme.
2. **Theme and feature parity with the Bellu Code web app.** The TUI uses the web app's Bellu theme (light and dark palettes, the `#FF4A23` primary color), the same session timeline rows, composer behavior, tool renderers, navigation destinations, and keyboard shortcuts where a terminal can express them.

The TUI is a client of the existing core API. It does not add a second agent runtime.

The TUI source, assets, documentation, identifiers, configuration keys, environment variables, file names and user-facing strings must not contain the name of the reference TUI or its product-name word in any form. This is enforced by an automated check (Requirement 18). This spec follows the same rule and refers to the upstream project only as "the reference TUI".

## Glossary

- **TUI**: The Bellu Code terminal user interface started by `bellu tui`.
- **Core**: The Bellu Code Go server that exposes the HTTP API under `/api`.
- **Core_API**: The HTTP endpoints of the Core, including session, message, permission, question, provider, model, config, project, MCP, skill, command, worktree, schedule and file endpoints.
- **Event_Stream**: The SSE stream at `GET /api/event`. Event types include `server.connected`, `server.heartbeat`, `server.resync`, `session.created`, `session.deleted`, `session.idle`, `session.error`, `message.updated`, `message.part.updated`, `message.removed`, `permission.requested`, `permission.replied`, `question.asked` and `question.replied`.
- **Web_App**: The Bellu Code web application in `web/packages/app`.
- **Reference_TUI**: The open-source terminal coding-agent interface used as the feature-parity benchmark. It is referred to by this label only.
- **Bellu_Theme**: The theme defined in `web/packages/ui/src/brand/themes/bellu.json`, with a light palette and a dark palette.
- **Theme_Token**: A named color in a theme, such as `primary`, `success`, `warning`, `error`, `info`, `diffAdd`, `diffDelete`, `text-strong`, `text-base`, `text-weak`, `border-weak-base`, `surface-base` or `syntax-keyword`.
- **Session_View**: The TUI screen that shows the timeline and composer for one session.
- **Timeline**: The ordered list of rows in the Session_View: user messages, assistant text, reasoning blocks, tool calls, diffs and status rows.
- **Composer**: The multi-line prompt input at the bottom of the Session_View.
- **Home_View**: The TUI screen shown when no session is open, containing the logo, the Composer, and recent sessions.
- **Command_Palette**: A searchable list of TUI actions opened by a shortcut.
- **Dialog**: A modal overlay used for selection or confirmation, such as the model picker.
- **Leader_Key**: A prefix key that starts a two-key shortcut sequence.
- **Tool_Renderer**: The TUI component that displays one tool call. Renderers exist for read, write, edit, patch, shell, subagent, artifact, codemode, list, glob, grep, webfetch, websearch, worktree, schedule, skill, question and todo, with a generic fallback.
- **Color_Depth**: The number of colors the terminal supports: truecolor (24-bit), 256 colors, or 16 colors.
- **Forbidden_Term**: The upstream product name and its case, spacing, hyphen and underscore variants. The Forbidden_Term check builds its pattern at run time from fragments, so the check source does not contain the term literally.
- **TUI_Scope**: All files that belong to the TUI: its Go packages, assets, theme files, tests, fixtures, documentation, build and release configuration entries, and the `bellu tui` help text.
- **Parity_Matrix**: A document in the TUI_Scope that lists each Reference_TUI capability and each Web_App capability in scope, with the TUI requirement or test that covers it, or a recorded reason for exclusion.
- **Find_Bar**: The single-line input in the Session_View that searches the text of the Timeline and shows the number of matches.
- **Session_Tab**: One entry in the tab strip of the Session_View that stands for an open session. Tabs are numbered from 1 in display order.
- **Stash**: The saved list of Composer drafts kept in the TUI data directory, newest first.
- **Which_Key_Panel**: The overlay that lists the second keys that complete a pending Leader_Key sequence.
- **Thinking_Mode**: One of three states for reasoning blocks: `shown` (expanded), `collapsed` (one-line summary) and `hidden` (no row).
- **Half_Block_Preview**: A rendering of an image as terminal cells using the upper half block character with a foreground and a background color per cell.
- **Route_Screen**: A TUI screen that fills the Session_View area and is opened by a route identifier, such as Stats, the Diff_Viewer or the component gallery.
- **Unread_Mark**: A mark on a Session_Tab that shows a background session finished a turn (`activity`) or failed (`error`) while another tab was active.
- **Tab_History**: The list of the last 50 activated Session_Tabs with a current position, used by the history back and forward commands.
- **Terminal_Screen**: The in-memory screen model of one terminal panel: cells with colors and attributes, the cursor, the alternate screen and the scrollback.
- **Terminal_Tab**: One terminal WebSocket of a session shown in the terminal panel. A session can have several.
- **Diff_Viewer**: The Route_Screen that shows the changed files of a session as a file tree and the diff of the selected file with hunks and Review_Marks.
- **Review_Mark**: A mark on a file in the Diff_Viewer that records the user has reviewed it.
- **Queue_Panel**: The panel that lists the pending inbox items of a session and lets the user reorder and cancel them.
- **Pin**: A local mark on a session that keeps it at the top of the session list Dialog.
- **Anchor**: The identifier `<message id>/<part id>` of a Timeline row, used to scroll to that row.
- **Startup_Splash**: The full-screen loading screen shown while the first Core data has not arrived.
- **Error_Screen**: The screen shown after an unrecoverable panic in the view code, with the error, the stack trace and the actions copy report, restart and quit.
- **Diagnostics_Screen**: The section that lists the failed request, its status, the Core message, the Core version and the time, with retry and copy actions.
- **Shell_Output_Dialog**: The Dialog that shows the command, status and recent output of one background shell.
- **Export_Options Dialog**: The Dialog that asks for the format and content options of a session export.
- **Worktree_Name_Dialog**: The Dialog that asks for the name of a new worktree.
- **Turn_Footer**: The one-line row under the last assistant message of a turn that shows the agent, the model, the duration and the output speed.
- **Verbosity_Level**: One of `low`, `medium` and `high`, the level of detail of the Timeline for tool, reasoning and compaction parts.
- **Activity_Summary**: The one-line row that stands for a run of tool and reasoning parts at the `low` Verbosity_Level, such as `3 commands, 1 edit, 2 reads`.
- **Scrollbar**: The one-column bar next to the Timeline that shows the visible part of the content as a thumb on a track.
- **Link_Span**: A range of cells of the Timeline that holds an address or a session identifier that a click opens.
- **Pane_Handle**: The one-column drag target on the left edge of the docked sidebar that changes the sidebar width.
- **Key_Sequence**: A binding of two or more chords without the Leader_Key, such as `g g`.
- **Composer_Job_Tabs**: The tab row above the Composer with the tabs `Subagents`, `Shells`, `Jobs` and `Terminals`.
- **Path_Menu**: The Dialog with the actions for one path: copy the path and reveal its folder in the file manager.
- **Frecency_Score**: The number `frequency / (1 + days since last use)` that ranks file completions by how often and how recently they were used.
- **Media_Gallery**: The Dialog that lists the attachments of the session and shows them one at a time.
- **Draft_Move**: The action that creates a worktree, switches the session to it and keeps the Composer draft.

## Requirements

### Requirement 1: Launch and connection

**User Story:** As a developer, I want to start the TUI with one command, so that I can use Bellu Code from my terminal.

#### Acceptance Criteria

1. WHEN the user runs `bellu tui` without `--session` or `--continue` and the Core connection succeeds, THE TUI SHALL display the Home_View.
2. WHEN the user runs `bellu tui` without `--url` and no Core is reachable at the configured address, THE TUI SHALL start an embedded Core on a free local port, connect to it, and stop that Core when the TUI exits, including exit caused by SIGINT, SIGTERM or a terminal hang-up.
3. WHERE the user passes `--url <address>`, THE TUI SHALL connect to the Core at that address and SHALL NOT start an embedded Core, even when that address is unreachable.
4. WHERE the Core requires authentication, THE TUI SHALL send the same credential the `bellu` CLI uses for other Core clients.
5. WHERE the user passes `--session <id>`, THE TUI SHALL open the session with that identifier in the Session_View.
6. WHERE the user passes `--continue`, THE TUI SHALL open the session of the current project with the latest update time in the Session_View.
7. WHERE the user passes `--prompt <text>`, THE TUI SHALL place the text in the Composer of the first view shown, without sending it, and SHALL keep the cursor at the end of the text.
8. WHERE the user passes `--model <provider/model>` or `--agent <name>`, THE TUI SHALL select that model or agent for new prompts.
9. IF the Core connection cannot be established within 10 seconds of starting `bellu tui`, including the time to start an embedded Core, THEN THE TUI SHALL restore the terminal, exit with a non-zero status, and print the address that failed and the error text.
10. THE TUI SHALL be included in the same `bellu` executable that provides the other `bellu` subcommands.
11. IF the Core rejects the credential or the TUI has no credential and the Core requires one, THEN THE TUI SHALL exit with a non-zero status and print a message indicating that authentication failed, without printing the credential value.
12. IF the user passes both `--session` and `--continue`, THEN THE TUI SHALL exit with a non-zero status before connecting and print a message naming the two conflicting options.
13. IF `--session <id>` names a session that the Core does not return, THEN THE TUI SHALL exit with a non-zero status and print a message that contains the identifier. IF `--continue` is passed and the current project has no sessions, THEN THE TUI SHALL display the Home_View with a notice indicating that no session exists to continue.
14. IF `--model <provider/model>` or `--agent <name>` names a model or agent that the Core does not list, THEN THE TUI SHALL keep the previously active selection and display a notice that contains the unknown value.

### Requirement 2: Bellu theme parity

**User Story:** As a user of both the web app and the terminal, I want the TUI to look like the Bellu Code web app, so that the product feels consistent.

#### Acceptance Criteria

1. THE TUI SHALL load its default theme from the Bellu_Theme light and dark palettes, applying the Bellu_Theme override values over the base values, and SHALL use the same Theme_Token names as the Web_App.
2. THE TUI SHALL render focus indicators, the active agent marker, selected list items and the Composer prompt marker in the color of the Bellu_Theme `primary` Theme_Token (`#FF4A23`).
3. WHEN the terminal reports a light or dark background, THE TUI SHALL select the matching Bellu_Theme palette within 100 ms of the report.
4. IF the terminal does not report its background within 1 second of startup, THEN THE TUI SHALL use the Bellu_Theme dark palette.
5. WHEN the user selects a theme mode of light, dark or system in the theme Dialog, THE TUI SHALL re-render all visible content with the selected mode within 100 ms and SHALL save the mode to the Core configuration, where `system` follows the terminal-reported background.
6. IF saving the theme mode to the Core configuration fails, THEN THE TUI SHALL keep the selected mode applied for the current run and show an error message indicating that the mode was not saved.
7. THE TUI SHALL read the theme mode from the same Core configuration value that the Web_App writes, and WHEN that value changes, THE TUI SHALL apply the new mode without restart.
8. WHERE the terminal Color_Depth is 256 colors or 16 colors, THE TUI SHALL map each Theme_Token to the color in that depth with the smallest Euclidean distance in RGB space to the Theme_Token's truecolor value, and WHERE two colors are equally near, THE TUI SHALL choose the one with the lower palette index.
9. WHERE the user provides a custom theme file in the same JSON schema as the Bellu_Theme, THE TUI SHALL load it and list it by name in the theme Dialog.
10. IF a custom theme file omits a Theme_Token, THEN THE TUI SHALL use the Bellu_Theme value of that Theme_Token for the active palette.
11. IF a custom theme file is unreadable, is not valid JSON, or contains a Theme_Token value that is not a valid hex color, THEN THE TUI SHALL keep the previous theme and show an error message that names the file.
12. THE TUI SHALL render diff additions with the `diffAdd` Theme_Token, diff deletions with the `diffDelete` Theme_Token, and syntax highlighting with the `syntax-*` Theme_Tokens.
13. WHILE the environment variable `NO_COLOR` is set to a non-empty value, THE TUI SHALL emit no color escape sequences and SHALL distinguish focus, selection, diff additions, diff deletions and error states by text attributes (bold, underline or reverse video) and symbols.
14. FOR ALL Theme_Tokens in the Bellu_Theme and for both light and dark modes, the color computed by the TUI at truecolor depth SHALL equal the hex value the Web_App resolves for the same Theme_Token and mode (theme parity property).

### Requirement 3: Home view

**User Story:** As a user, I want a start screen that matches the web app home, so that I can begin a task or resume work quickly.

#### Acceptance Criteria

1. WHEN the TUI starts without an open session, THE Home_View SHALL display the Bellu Code logo in text form, the Composer, the absolute path of the active project, and the TUI version string.
2. WHEN the Home_View is displayed, THE Home_View SHALL list up to 10 sessions of the current project, ordered by last-updated time with the most recent first (the same order as the Web_App home page), showing for each session its title truncated with an ellipsis to the available row width and its age in relative form (for example "5m ago").
3. IF the current project has no sessions, THEN THE Home_View SHALL show an empty-state line in place of the session list and SHALL still show the Composer.
4. IF the Core_API request for the session list fails, THEN THE Home_View SHALL show an error indication in place of the session list, keep the Composer usable, and retry the request when the Event_Stream reconnects or when the user triggers a refresh.
5. WHEN the user moves the selection with the up or down key, THE Home_View SHALL move the selection by one session and SHALL keep the selected session visible, without wrapping past the first or last item.
6. WHEN the user presses Enter on a selected session, THE TUI SHALL open that session in the Session_View.
7. WHEN the user submits a non-empty prompt on the Home_View, THE TUI SHALL create a session through the Core_API, open the Session_View for that session, and send the prompt as its first message.
8. IF session creation or the first prompt send fails, THEN THE TUI SHALL remain on the Home_View, keep the typed prompt text in the Composer, and show an error message that states the failure.
9. WHEN the user submits an empty or whitespace-only prompt on the Home_View, THE TUI SHALL NOT create a session.
10. WHILE no provider is connected, THE Home_View SHALL show a notice that no provider is connected, together with the action that opens the provider connection Dialog.
11. WHEN the user activates the provider connection action on the Home_View, THE TUI SHALL open the provider connection Dialog.
12. IF the Core reports that first-run setup is incomplete, THEN THE Home_View SHALL show the same setup status text categories the Web_App shows and the action to complete it, and SHALL hide that status once the Core reports setup complete.
13. WHEN the terminal is resized, THE Home_View SHALL re-layout within 100 ms and SHALL keep the Composer and the version string visible down to a terminal size of 40 columns by 12 rows.

### Requirement 4: Session timeline

**User Story:** As a user, I want to watch the agent work in a timeline like the web app, so that I can follow reasoning, tool calls and results.

#### Acceptance Criteria

1. WHEN a `message.updated` or `message.part.updated` event arrives on the Event_Stream for the session open in the Session_View, THE Timeline SHALL update only the row that contains the changed message or part, and SHALL leave the rendered content of every other row unchanged.
2. THE Timeline SHALL render user messages, assistant text as Markdown, reasoning blocks, tool calls, diffs and session error rows in the order the Core returns the messages, and SHALL render the parts of one message in part order.
3. THE Timeline SHALL render Markdown headings (levels 1 to 6), emphasis, strong emphasis, ordered and unordered lists (nested up to 5 levels), block quotes, links, tables, inline code and fenced code blocks, and SHALL apply syntax highlighting to a fenced code block whose language label is one that the Web_App highlights, using Theme_Tokens of the active Bellu_Theme mode.
4. WHILE the assistant streams text, THE Timeline SHALL append each received text delta to the current assistant row in arrival order, and SHALL NOT drop or reorder any received text.
5. WHILE the user is scrolled to the bottom of the Timeline, THE Timeline SHALL keep the last line of the newest row visible after each update.
6. WHILE the user has scrolled up from the bottom of the Timeline, THE Timeline SHALL keep the first visible line unchanged when new content arrives, and SHALL show an indicator that new content exists below until the user scrolls back to the bottom.
7. WHEN the user presses the page-up, page-down, half-page-up, half-page-down, first-message or last-message shortcut, THE Timeline SHALL scroll by one viewport height, one viewport height, half the viewport height, half the viewport height, to the first message, or to the last message, respectively, and SHALL NOT scroll past the first or last line.
8. THE Timeline SHALL show each reasoning block collapsed to a one-line summary by default, and WHEN the user presses the thinking-visibility shortcut, THE Timeline SHALL expand all reasoning blocks if any is collapsed, or collapse all reasoning blocks if all are expanded.
9. WHEN the user presses the tool-detail shortcut, THE Timeline SHALL expand the output of all tool rows if any is collapsed, or collapse the output of all tool rows if all are expanded.
10. WHEN the user presses the timestamp shortcut, THE Timeline SHALL show the creation time of each message if timestamps are hidden, or hide them if shown, and SHALL show timestamps hidden by default.
11. WHEN the user opens the message action Dialog on a message, THE TUI SHALL offer the actions copy, revert to this message, fork from this message and view raw content, and SHALL run the selected action on that message only.
12. WHEN the TUI receives `server.resync` or re-establishes the Event_Stream after a disconnect, THE TUI SHALL reload the messages of the open session through the Core_API, rebuild the Timeline from them, and keep the scroll position if the user was scrolled up.
13. WHEN a Timeline update for one streamed row arrives, THE TUI SHALL finish redrawing within 50 ms on a session with 500 rows, measured from event receipt to the end of the frame write.
14. IF the Core_API reload in criterion 12 fails, THEN THE TUI SHALL keep the previously rendered Timeline, show an error notice that states the reload failed, and retry the reload up to 3 times at 2-second intervals.
15. IF a message part has a type that the Timeline has no renderer for, THEN THE Timeline SHALL render that part as a generic row that shows the part type name, and SHALL NOT omit the row or stop rendering later rows.
16. WHEN the open session contains no messages, THE Timeline SHALL show an empty-state row that states the session has no messages yet.

### Requirement 5: Composer

**User Story:** As a user, I want a prompt editor with the same capabilities as the web composer, so that I can write, attach and send prompts efficiently.

#### Acceptance Criteria

1. THE Composer SHALL support multi-line editing of up to 100,000 characters, with cursor movement by character, word, line and buffer boundaries, selection, undo and redo with a history of at least 100 edit steps, and kill-and-yank of text.
2. WHEN the user presses the submit shortcut and the input contains at least one non-whitespace character or one attachment chip, THE Composer SHALL send the prompt to the Core through the session prompt endpoint and clear the input after the Core accepts it. WHEN the user presses the submit shortcut and the input contains only whitespace and no attachment chip, THE Composer SHALL NOT send a prompt and SHALL leave the input unchanged.
3. WHEN the user presses the newline shortcut, THE Composer SHALL insert a line break at the cursor position.
4. WHEN the user types `/` as the first character of the input, THE Composer SHALL show the slash-command list from the Core command endpoint, including skill commands, and SHALL filter it by the typed text within 100 ms of each keystroke, showing at most 50 entries and an empty-state row when no command matches. WHEN the user presses the escape key or deletes the `/`, THE Composer SHALL close the list.
5. WHEN the user submits a slash command, THE Composer SHALL execute it through the session command endpoint with the command name and the remaining text as its arguments, and SHALL clear the input after the Core accepts it.
6. WHEN the user types `@`, THE Composer SHALL show a popup of files and agents from the Core file-find endpoint, filtered by the text typed after the `@` within 100 ms of each keystroke, showing at most 50 entries and an empty-state row when nothing matches. WHEN the user presses the escape key or deletes the `@`, THE Composer SHALL close the popup.
7. WHEN the user picks an `@` target, THE Composer SHALL replace the typed `@` text with a mention of that target, and the Core SHALL resolve the mention when the prompt is sent.
8. WHEN the user presses the history-previous or history-next shortcut, THE Composer SHALL replace the input with the previous or next prompt of the current project, from the most recent 100 prompts. WHEN no earlier or later prompt exists, THE Composer SHALL leave the input unchanged.
9. WHEN the user submits input whose first character is `!`, THE Composer SHALL run the rest of the line as a session shell command through the Core and show its output in the Timeline.
10. WHEN the user pastes an image or a file path to an image or document, THE Composer SHALL upload it through the Core upload endpoint and, after the upload succeeds, show an attachment chip with the file name.
11. WHEN the user pastes text longer than 5 lines, THE Composer SHALL insert it as a single collapsed paste chip that shows the line count and SHALL send the full text when the prompt is submitted.
12. WHEN the user presses the external-editor shortcut and the `EDITOR` environment variable names a program, THE Composer SHALL open the content in that program, suspend the TUI until the program exits, and load the saved result into the input.
13. THE Composer SHALL save an unsent draft per session within 1 second of the last edit and restore it when the user reopens the session.
14. WHILE the session is busy, THE Composer SHALL accept further prompts and queue them through the Core, up to 20 queued prompts, and the TUI SHALL show the queued prompts in a queue panel in submission order. IF the queue already holds 20 prompts, THEN THE Composer SHALL keep the typed text and show an error message indicating that the queue is full.
15. THE Composer SHALL show the current agent, model, reasoning effort and context usage, using the Core composer-status endpoint, and SHALL update them within 1 second of a change reported by the Core.
16. IF the Core rejects a prompt, THEN THE Composer SHALL keep the typed text, mentions and attachment chips, and show an error message containing the reason reported by the Core.
17. IF an upload started by a paste fails or the Core rejects the file type or size, THEN THE Composer SHALL show no attachment chip, leave the input text unchanged, and show an error message indicating the reason.
18. IF the user presses the external-editor shortcut and the `EDITOR` environment variable is unset or empty, or the named program cannot start or exits with a non-zero status, THEN THE Composer SHALL keep the existing input unchanged and show an error message indicating the cause.

### Requirement 6: Agents, models, effort and variants

**User Story:** As a user, I want to change agent, model and reasoning effort from the keyboard, so that I can tune each task.

#### Acceptance Criteria

1. WHEN the user presses the next-agent or previous-agent shortcut in the Session_View or Home_View, THE TUI SHALL make the next or previous agent in the order the Core lists them the active agent, wrapping from the last agent to the first and from the first to the last, and SHALL show the new agent name in the Composer area within 100 ms.
2. IF the Core lists fewer than 2 agents, THEN WHEN the user presses the next-agent or previous-agent shortcut, THE TUI SHALL keep the active agent unchanged.
3. WHEN the user opens the model Dialog, THE TUI SHALL list models grouped by provider, with a "Favorites" group first, a "Recent" group second holding up to 5 most recently used models that are not favorites, and the remaining models after them, together with a search field that has input focus.
4. WHEN the user types in the model Dialog search field, THE TUI SHALL show only models whose provider name or model name contains the typed text, ignoring letter case, and SHALL update the list within 100 ms of each keystroke.
5. IF no model matches the search text, THEN THE TUI SHALL show an empty-result message in the model Dialog and SHALL keep the search text.
6. WHEN the user selects a model in the model Dialog, THE TUI SHALL close the Dialog, show the selected model name in the Session_View header, and use that model for every prompt the user sends in the current session after the selection.
7. WHEN the user presses the cycle-recent-model shortcut, THE TUI SHALL switch to the next model in the recently-used list of up to 5 models, wrapping from the last entry to the first, and SHALL show the new model name in the Session_View header.
8. IF the recently-used list holds fewer than 2 models, THEN WHEN the user presses the cycle-recent-model shortcut, THE TUI SHALL keep the current model and show a notice that no other recent model exists.
9. WHEN the user opens the effort control, THE TUI SHALL list, in the order the Core reports them, only the effort levels that the selected model supports according to the Core model endpoint, and SHALL mark the current level.
10. IF the Core reports no effort levels for the selected model, THEN WHEN the user opens the effort control, THE TUI SHALL show a notice that the model has no effort setting and SHALL NOT list any level.
11. WHEN the user selects an effort level, THE TUI SHALL use that level for every prompt the user sends in the current session after the selection and SHALL show the level in the Session_View.
12. WHEN the user toggles a model as favorite, THE TUI SHALL send the change to the Core configuration and, after the Core confirms it, show the model in or remove it from the Favorites group.
13. IF the Core rejects or fails to save a favorite toggle, THEN THE TUI SHALL keep the previous favorite state and show an error message.
14. IF the selected model does not support the current effort level, THEN THE TUI SHALL select the supported level nearest to the current level in the order the Core reports the levels, choosing the lower level when two levels are equally near, and SHALL show a notice naming the previous and the new level.
15. IF the Core model list request fails, THEN THE TUI SHALL show an error message in the model Dialog, SHALL keep the current model and effort level, and SHALL allow the user to retry.

### Requirement 7: Tool renderers

**User Story:** As a user, I want each tool call shown the way the web app shows it, so that I can read results at a glance.

#### Acceptance Criteria

1. THE TUI SHALL provide a Tool_Renderer for each of the 19 tool names that the Web_App registers: read, write, edit, patch, shell, subagent, task, artifact, codemode, list, glob, grep, webfetch, websearch, worktree, schedule, skill, question and todo.
2. IF a tool call has a tool name with no registered Tool_Renderer, THEN THE TUI SHALL use the generic Tool_Renderer that shows the tool name, an input summary of at most 200 characters, and the output.
3. WHILE a tool call has the status pending or running, THE Tool_Renderer SHALL show an animated spinner and the running label that the Web_App tool formatter defines for that tool name.
4. IF a tool call ends with status error, THEN THE Tool_Renderer SHALL show an error card containing the error message, with the message text in the `error` Theme_Token, and SHALL keep the tool input visible.
5. WHEN an edit, write or patch Tool_Renderer displays a diff, THE Tool_Renderer SHALL show line numbers, added lines in the `diffAdd` Theme_Token and removed lines in the `diffDelete` Theme_Token, in a split layout if the terminal is at least 120 columns wide and in a unified layout if it is narrower than 120 columns.
6. WHEN the terminal width crosses the 120-column threshold while a diff is displayed, THE Tool_Renderer SHALL switch to the matching layout within 200 milliseconds and SHALL keep the same diff content.
7. WHEN a shell tool call is displayed, THE shell Tool_Renderer SHALL show the command, the working directory, the exit status and the output, and SHALL truncate output longer than the configured line limit (default 10 lines, allowed range 1 to 1,000) and show an expand action with the count of hidden lines.
8. WHEN the user activates the expand action of a truncated shell output, THE shell Tool_Renderer SHALL show all output lines, and WHEN the user activates it again, THE shell Tool_Renderer SHALL return to the truncated view.
9. WHEN a todo tool call is displayed, THE todo Tool_Renderer SHALL show each todo item on its own row with a status marker that differs for each of the three statuses: pending, in progress and completed.
10. WHEN a subagent tool call is displayed, THE subagent Tool_Renderer SHALL show the subagent name and its status (pending, running, completed or error).
11. WHEN the user activates a subagent Tool_Renderer that has a child session, THE TUI SHALL open that child session in the Session_View.
12. IF the user activates a subagent Tool_Renderer that has no child session, THEN THE TUI SHALL keep the current Session_View and show a notice that no child session exists.
13. WHEN two or more consecutive tool calls of the same kind (read, list, glob or grep) appear in the Timeline with no other row between them, THE TUI SHALL group them into one row that is collapsed by default, shows the call count, and expands on user activation to list each call, as the Web_App does.
14. THE TUI SHALL show tool names, paths and output with the same display labels as the Web_App tool formatter, for all 19 tool names listed in criterion 1.

### Requirement 8: Permissions and questions

**User Story:** As a user, I want to approve or deny agent actions and answer agent questions without leaving the terminal.

#### Acceptance Criteria

1. WHEN a `permission.requested` event arrives for any session the user can see, THE TUI SHALL show a permission prompt that displays the session title, the tool name, the target path or command, and three choices labeled allow once, allow always and deny.
2. WHEN the user chooses a permission answer, THE TUI SHALL send it through the Core permission reply endpoint, remove the prompt after the Core accepts the reply, and show the next pending prompt in arrival order if one exists.
3. IF the Core permission reply endpoint rejects the reply or is unreachable, THEN THE TUI SHALL keep the prompt open, show an error message indicating the reply failed, and allow the user to choose again.
4. WHEN a `permission.replied` event arrives from another client, THE TUI SHALL remove the matching prompt within 1 second and SHALL NOT send a reply for it.
5. WHEN a permission request carries a file edit, THE TUI SHALL show the diff of the proposed change in the permission prompt, with added and removed lines styled with the `diffAdd` and `diffDelete` Theme_Tokens.
6. WHEN a `question.asked` event arrives, THE TUI SHALL show a question prompt with the question text, the options, a single-choice or multiple-choice selection as the question requests, and a free-text answer field.
7. WHEN the user submits an answer to a question, THE TUI SHALL send the selected options and free-text value through the Core question reply endpoint and remove the prompt after the Core accepts the reply.
8. WHEN the user dismisses a question, THE TUI SHALL send the dismissal through the Core question dismiss endpoint and remove the prompt after the Core accepts it.
9. IF the user submits a question answer with no option selected and an empty free-text field, THEN THE TUI SHALL keep the prompt open and show a message indicating an answer is required.
10. WHEN the TUI starts or reconnects to the Event_Stream, THE TUI SHALL load pending permissions and questions through the Core list endpoints and show a prompt for each, replacing any prompt already shown for the same request id.
11. WHEN the user opens the approvals Dialog, THE TUI SHALL list, create, edit and delete permission rules through the Core permission rule endpoints, and SHALL show the updated list after each successful change.
12. IF a permission rule create, edit or delete request fails, THEN THE TUI SHALL keep the approvals Dialog open, leave the listed rules unchanged, and show an error message indicating the failure.
13. WHILE at least one permission or question prompt for a session is pending, THE TUI SHALL show a pending-action badge on that session in the session list and sidebar, and SHALL remove the badge within 1 second after the last pending prompt for that session is removed.

### Requirement 9: Session management

**User Story:** As a user, I want to manage sessions like in the web app, so that I can switch, branch and clean up my work.

#### Acceptance Criteria

1. WHEN the user opens the session list Dialog, THE TUI SHALL list sessions with title, project, age and busy state, in the same grouping and order as the Web_App navigation, and SHALL render the list within 200 ms for up to 1,000 sessions.
2. WHEN the user types in the session list search field, THE TUI SHALL show only sessions whose title or project contains the typed text (case-insensitive) and SHALL show an empty-result indicator if no session matches.
3. WHEN the user selects the new-session action, THE TUI SHALL create a session in the current project through the Core and open it in the Session_View.
4. IF the Core rejects or fails session creation, THEN THE TUI SHALL stay on the current view, show an error message indicating the failure, and leave the existing session list unchanged.
5. WHEN the user submits a new session title of 1 to 200 characters after trimming leading and trailing whitespace, THE TUI SHALL send the title to the Core and, after the Core accepts it, update the Session_View header and the session list.
6. IF the new title is empty after trimming, longer than 200 characters, or rejected by the Core, THEN THE TUI SHALL keep the previous title, show an error message indicating the reason, and keep the rename input open with the typed text.
7. WHEN the user chooses delete on a session, THE TUI SHALL show a confirmation Dialog that names the session title, and WHEN the user confirms, THE TUI SHALL delete the session through the Core, remove it from the session list, and return to the Home_View if the deleted session was open.
8. IF the user cancels the delete confirmation or the Core fails the delete, THEN THE TUI SHALL keep the session in the list and, on Core failure, show an error message indicating the failure.
9. WHEN the user chooses fork on a message, THE TUI SHALL create a forked session from that message through the Core fork endpoint and open the forked session, leaving the original session unchanged.
10. WHEN the user chooses undo or revert on a message, THE TUI SHALL revert the session to that message through the Core, show the reverted state in the Timeline, and restore the reverted prompt text in the Composer.
11. WHEN the user chooses redo while the session has reverted messages, THE TUI SHALL restore the reverted messages through the Core and show them in the Timeline.
12. IF the session has no reverted messages, THEN THE TUI SHALL ignore the redo action and show a notice that there is nothing to redo.
13. IF the Core fails a fork, revert or redo request, THEN THE TUI SHALL keep the current Timeline and Composer text unchanged and show an error message indicating the failure.
14. WHEN the user chooses compact, THE TUI SHALL call the Core compact endpoint, show a progress row in the Timeline while compaction runs, and replace it with a result row on completion.
15. IF the Core fails compaction, THEN THE TUI SHALL show an error row in the Timeline and keep the existing messages unchanged.
16. WHEN the user presses the interrupt shortcut while the session is busy, THE TUI SHALL call the Core interrupt endpoint and show an interrupt-pending indicator, and WHEN the user presses the shortcut a second time within 2 seconds of the first press, THE TUI SHALL confirm the stop without showing a Dialog.
17. IF the user presses the interrupt shortcut while the session is not busy, THEN THE TUI SHALL take no action.
18. WHEN the user chooses export, THE TUI SHALL write the session transcript returned by the Core export endpoint to a new file in the working directory and show the absolute file path.
19. IF the export file cannot be written or the Core export fails, THEN THE TUI SHALL show an error message indicating the cause and SHALL NOT create a partial file.
20. WHEN the user uses the child-session navigation shortcuts, THE TUI SHALL open the next or previous session in the Core session tree (parent, then its subagent sessions in creation order), and IF there is no parent or child in that direction, THEN THE TUI SHALL stay on the current session.
21. WHEN the Session_View header is rendered or any of its values change, THE Session_View header SHALL show the session title, project, current agent, model and context usage as a percentage of the model context window from 0% to 100%, truncating the title with an ellipsis if it exceeds the available width.

### Requirement 10: Navigation and panels

**User Story:** As a user, I want the same destinations as the web app navigation, so that I can reach every area from the terminal.

#### Acceptance Criteria

1. THE TUI SHALL provide navigation destinations for Home, Session, Projects, Customize, Settings, Security Findings, Security BOM and Security Scanners, using the same destination names and order as the Web_App routes, and each destination SHALL be reachable from both the Command_Palette and the search Dialog.
2. WHEN the user toggles the sidebar, THE TUI SHALL show or hide a navigation sidebar that lists projects with their sessions, and THE TUI SHALL save the toggle state in the Bellu Code data directory and restore it on the next run.
3. WHILE the terminal is narrower than 100 columns, THE TUI SHALL hide the sidebar by default, and WHEN the user requests the sidebar, THE TUI SHALL show it as an overlay that closes when the user selects a session or presses the cancel key.
4. WHEN the user opens the search Dialog, THE TUI SHALL search sessions, files, commands and destinations from one field, group the results by those four types, show at most 50 results per group, update the results within 200 ms after each keystroke, and show a no-results message when all groups are empty.
5. THE Session_View SHALL provide panels for changed files and diffs, file tree and file viewer, context and token statistics, background tasks, queued prompts, worktrees, schedules and artifacts, each reachable from the Command_Palette.
6. WHEN the user opens the changes panel, THE TUI SHALL list the files changed in the session with the number of added and removed lines for each file (shown as "binary" for binary files), and WHEN the user selects a file, THE TUI SHALL show its diff. IF the session has no changed files, THEN THE TUI SHALL show a message stating that there are no changes.
7. WHEN the user opens the terminal panel, THE TUI SHALL attach to the session terminal endpoint, forward keyboard input and terminal size changes to it, and detach and return focus to the Session_View when the user presses the panel-close shortcut. IF the attach fails or the terminal connection drops, THEN THE TUI SHALL show an error message indicating the failure and keep the Session_View usable.
8. WHEN the user opens the projects page, THE TUI SHALL list, add and remove projects through the Core project endpoints and switch the current project. WHEN the user removes a project, THE TUI SHALL ask for confirmation first and SHALL NOT delete any files on disk. IF the Core rejects an add or remove, THEN THE TUI SHALL show the Core error message and leave the project list unchanged.
9. WHEN the user opens a security page, THE TUI SHALL list findings, BOM entries or scanner projects from the same Core endpoints as the Web_App, and SHALL show critical and high severity with the `error` Theme_Token, medium severity with the `warning` Theme_Token, and low and informational severity with the `info` Theme_Token. IF the list is empty, THEN THE TUI SHALL show a message stating that no entries exist.
10. WHEN the user opens the Customize page, THE TUI SHALL list skills, commands, agents and MCP servers and provide the same enable, disable, create and install actions as the Web_App. IF an action fails, THEN THE TUI SHALL show the Core error message and keep the item in its previous state.
11. IF a Core request for a destination, panel or search group fails, THEN THE TUI SHALL show an error message that names the destination or panel and offers a retry action, keep any data already displayed, and keep the rest of the TUI usable.
12. WHEN the user presses the cancel key in a panel, page or overlay opened from the Session_View, THE TUI SHALL close it and return focus to the Composer with its content and the Timeline scroll position unchanged.

### Requirement 11: Settings and provider connection

**User Story:** As a user, I want to configure providers, models and preferences from the terminal, so that I do not need the web app for setup.

#### Acceptance Criteria

1. WHEN the user opens settings, THE TUI SHALL list the pages General, Appearance, Models, Providers, Security knowledge graph, Projects, MCP, Plugins, Skills and Saved approvals, in the same order and with the same labels as the Web_App settings pages (the Web_App is the reference for these labels; the Web_App has no Account page).
2. WHEN the user opens the provider connection Dialog, THE TUI SHALL list every provider returned by the Core provider endpoints and mark each provider as connected or not connected.
3. WHEN the user selects a provider that uses a credential, THE TUI SHALL prompt for the credential in a masked input and submit it through the Core provider endpoints.
4. WHEN the user selects a provider that uses a login flow, THE TUI SHALL start that flow through the Core provider endpoints.
5. WHERE a provider login uses a browser URL or device code, THE TUI SHALL display the URL and the code, and SHALL poll the Core every 2 seconds until the login completes, fails, is cancelled by the user, or 10 minutes elapse.
6. WHEN a provider login completes, THE TUI SHALL close the login prompt, mark the provider as connected within 1 second, and refresh the model list.
7. IF a provider login fails, is cancelled, or times out, THEN THE TUI SHALL show an error message indicating the reason, keep the provider marked as not connected, and offer retry.
8. IF the Core is unreachable while the user submits a credential or starts a login, THEN THE TUI SHALL show an error message indicating the Core is unreachable and keep the entered input in the Dialog.
9. WHEN the user changes a setting, THE TUI SHALL write it through the Core config endpoint and, after the Core confirms the write, show the value returned by the Core.
10. WHEN the Core reloads configuration, THE TUI SHALL apply the new values to all open settings pages and views within 1 second, without restarting the TUI.
11. IF a settings write fails validation, THEN THE TUI SHALL show the Core error message next to the field and keep the previous value in the field and in the Core configuration.
12. THE TUI SHALL NOT print credential values in the Timeline, logs or error messages. THE TUI SHALL show a masked value instead, using only bullet characters and at most the last 4 characters of the credential.

### Requirement 12: Command palette and keybindings

**User Story:** As a power user, I want a command palette and configurable shortcuts, so that every action is reachable by keyboard.

#### Acceptance Criteria

1. WHEN the user presses the palette shortcut (default `ctrl+p`), THE TUI SHALL open the Command_Palette within 100 ms, listing every TUI action with its current shortcut (or an empty shortcut column if the action has none) and a search field that has input focus. WHEN the user types in the search field, THE TUI SHALL apply case-insensitive fuzzy matching to action names and update the list within 100 ms of each keystroke, ordered by match score. IF no action matches, THEN THE TUI SHALL show an empty-result indication and keep the search text. WHEN the user selects an action, THE TUI SHALL close the Command_Palette and run that action.
2. THE TUI SHALL provide a Leader_Key whose default is `ctrl+x`.
3. THE TUI SHALL provide default shortcuts for the actions in the Web_App shortcut set (home, toggle sidebar, search) and in the Reference_TUI shortcut set (new session, session list, model list, agent cycle, theme list, status, help, undo, redo, compact, interrupt, exit, editor, copy, page scroll). Each of these actions SHALL have exactly one default shortcut, and each SHALL be reachable from the Command_Palette.
4. WHERE the user defines a keybinding in the TUI configuration, THE TUI SHALL use it in place of the default for that action. IF a configured keybinding string cannot be parsed or names an unknown action, THEN THE TUI SHALL report the invalid entry at startup, ignore that entry, and keep the default for that action.
5. IF two actions have the same keybinding in the same context, THEN THE TUI SHALL report the conflict at startup, naming both actions and the key, and SHALL keep the default for the later action. The TUI SHALL start normally after reporting the conflict.
6. WHEN the user opens the help Dialog, THE TUI SHALL list all actions with their current keys, reflecting configured overrides rather than defaults.
7. WHILE a Dialog is open, THE TUI SHALL route all key input to the Dialog and SHALL NOT run Session_View shortcuts. WHEN the user presses the cancel key (default `esc`), THE TUI SHALL close the Dialog and discard any unconfirmed selection.
8. THE TUI SHALL support mouse input for selecting list items, clicking Dialog options, scrolling the Timeline and focusing the Composer.
9. WHEN the user presses the copy shortcut or selects text with the mouse, THE TUI SHALL copy the selected text to the system clipboard using OSC 52 or a platform clipboard command. IF no text is selected when the user presses the copy shortcut, THEN THE TUI SHALL leave the clipboard unchanged.
10. WHEN the user presses the Leader_Key, THE TUI SHALL wait up to 2 seconds for a second key. WHEN the second key matches a Leader_Key sequence, THE TUI SHALL run the bound action. IF the second key matches no sequence or 2 seconds pass without a second key, THEN THE TUI SHALL cancel the sequence, discard the pending key without inserting it into the Composer, and return to normal key handling.
11. WHERE the user disables mouse support in configuration, THE TUI SHALL ignore all mouse events, and keyboard input SHALL continue to work for every action.
12. IF the clipboard copy fails (OSC 52 is not supported by the terminal and no platform clipboard command is available or the command exits with a non-zero status), THEN THE TUI SHALL show an error notification indicating that the copy failed, within 1 second, and SHALL keep the selection.

### Requirement 13: Status and notifications

**User Story:** As a user, I want to see connection and agent state, so that I know what the TUI and Core are doing.

#### Acceptance Criteria

1. THE Session_View SHALL show a status strip containing the agent state (one of idle, busy, waiting for permission, waiting for answer, error), the Event_Stream connection state (one of connected, reconnecting), and the context usage as an integer percentage from 0 to 100, and SHALL update the strip within 200 ms of the Event_Stream event or Core_API response that changes any of these values.
2. IF the Core reports no context limit or no usage for the open session, THEN THE Session_View SHALL show a placeholder in place of the context usage percentage instead of a number.
3. WHILE the Event_Stream is disconnected, THE TUI SHALL show a reconnecting indicator and retry the connection, starting with a delay of 1 second and doubling the delay after each failed attempt up to a maximum of 30 seconds, with no limit on the number of attempts.
4. WHEN the Event_Stream connection is re-established, THE TUI SHALL clear the reconnecting indicator within 200 ms and reset the retry delay to 1 second.
5. WHEN the Event_Stream reconnects after having received at least one event, THE TUI SHALL send the identifier of the last event it received so that the Core replays the missed events.
6. IF the Core signals through a `server.resync` event that missed events cannot be replayed, THEN THE TUI SHALL reload the open session's messages and pending permission and question requests from the Core_API and SHALL replace the Timeline with the reloaded state.
7. WHEN a `session.error` event arrives for the open session, THE TUI SHALL append the error text to the Timeline and show an error toast containing the error text truncated to at most 200 characters.
8. WHEN a toast is shown, THE TUI SHALL remove it 5 seconds after it appears, except that an error toast SHALL remain until the user dismisses it, and THE TUI SHALL show at most 3 toasts at a time, dropping the oldest non-error toast first.
9. WHEN a session other than the open session finishes or needs permission or an answer, THE TUI SHALL show a toast that contains the session title, or the session identifier if the session has no title.
10. WHERE the user enables terminal notifications, WHEN the agent finishes or asks for permission or an answer while the terminal reports that it is unfocused, THE TUI SHALL emit one terminal bell or one desktop notification per event, and SHALL emit none while the terminal is focused.
11. WHEN the user opens the status Dialog, THE TUI SHALL show the Core version, each connected provider, each MCP server with its state, each plugin, and each loaded configuration path.
12. IF the Core_API request for status Dialog data fails or does not respond within 10 seconds, THEN THE TUI SHALL show the status Dialog with an error indication for the affected section and SHALL keep the sections that loaded.
13. WHEN a Core update is available, THE TUI SHALL show an update banner containing the new version number, as the Web_App does, and SHALL hide the banner for the rest of the TUI run once the user dismisses it.

### Requirement 14: Rendering, resizing and terminal behavior

**User Story:** As a user, I want the TUI to behave correctly in my terminal, so that it never corrupts my screen or hides input.

#### Acceptance Criteria

1. WHEN the TUI starts in a terminal, THE TUI SHALL switch to the terminal alternate screen, and WHEN the TUI exits by any path (normal quit, signal, or internal error), THE TUI SHALL restore the original screen contents, cursor visibility, and terminal input modes (raw mode, mouse reporting, bracketed paste) within 500 ms of the exit decision.
2. WHEN the terminal is resized, THE TUI SHALL complete a re-layout for the new size within 100 ms of receiving the resize notification, keep the Composer text and cursor position unchanged, and keep the same Timeline row visible, or keep the Timeline at its end if it was at its end before the resize.
3. WHEN the process receives SIGINT, SIGTERM or a terminal hang-up (on Windows, a console close or Ctrl+C event), THE TUI SHALL restore the terminal as in criterion 1 and exit with a non-zero status within 500 ms.
4. IF the TUI encounters an unrecoverable internal error, THEN THE TUI SHALL restore the terminal as in criterion 1, write the error message and stack trace to a log file, print the log file path to standard error, and exit with a non-zero status. IF the log file cannot be written, THEN THE TUI SHALL print the error message and stack trace to standard error instead.
5. IF standard input or standard output is not a terminal, THEN THE TUI SHALL write no terminal control sequences, print a message to standard error stating that `bellu tui` requires an interactive terminal on both standard input and standard output, and exit with a non-zero status.
6. THE TUI SHALL render each wide character (East Asian wide or fullwidth) and each emoji as 2 cells and each combining character as 0 cells, so that no rendered line exceeds the terminal width and borders and columns stay aligned.
7. WHILE the terminal size is at least 60 columns by 16 rows, THE TUI SHALL show the Session_View, the Home_View and every Dialog without clipped Composer input and without overlapping elements.
8. THE TUI SHALL run on the Linux, macOS and Windows terminals that the `bellu` executable supports, and SHALL meet criteria 1 to 7 on each.
9. WHILE the terminal size is below 60 columns or below 16 rows, THE TUI SHALL show a size warning that states the current size and the 60 by 16 minimum, and SHALL keep the Composer content and Timeline position unchanged.
10. WHEN the terminal size returns to at least 60 columns by 16 rows, THE TUI SHALL replace the size warning with the previous view within 100 ms.

### Requirement 15: Configuration

**User Story:** As a user, I want TUI preferences stored with my other Bellu Code settings, so that I manage one configuration.

#### Acceptance Criteria

1. WHEN the TUI starts, THE TUI SHALL read its preferences from the `tui` section of the Bellu Code configuration file and apply them before it renders the first frame. WHEN the user changes a preference, THE TUI SHALL write the change through the Core config endpoint and apply it to the running TUI within 200 ms of the Core confirming the write.
2. THE TUI SHALL support configuration of the following preferences, with these value domains:
   - theme: the name of an installed theme.
   - theme mode: one of `light`, `dark` or `system`.
   - keybindings: a mapping from a TUI action to one or more key sequences.
   - Leader_Key: one key chord.
   - mouse support: on or off.
   - scroll speed: a number of lines per scroll step, from 1 to 20 inclusive.
   - diff layout: one of `unified` or `split`.
   - tool output line limit: an integer from 1 to 1000 inclusive.
   - timestamp visibility: shown or hidden.
   - thinking visibility: shown or hidden.
   - notification settings: on or off for each notification the TUI supports.
3. WHERE a Bellu Code environment variable overrides a TUI preference, THE TUI SHALL use the environment value in place of the configuration file value. All such variables SHALL use the `BELLU_` prefix.
4. IF the `tui` section contains an unknown key, THEN THE TUI SHALL ignore the key, log one warning that names the key, and apply all other keys in the section.
5. THE TUI SHALL store its state files (prompt history, favorites, draft text, sidebar state) in the Bellu Code data directory.
6. FOR ALL valid `tui` configuration objects, serializing then parsing then serializing SHALL produce an equivalent object (round-trip property).
7. IF a `tui` preference value, or a `BELLU_` environment override of it, has the wrong type or is outside the value domain in criterion 2, THEN THE TUI SHALL ignore that value, use the next lower-precedence value (the configuration file value, then the built-in default), and log a warning that names the key. The TUI SHALL apply all other preferences unchanged.
8. IF writing a preference through the Core config endpoint fails or does not complete within 10 seconds, THEN THE TUI SHALL keep the previous value in effect, leave the configuration file content unchanged, and show an error notice that states the preference was not saved.
9. IF the Bellu Code data directory cannot be read or written, THEN THE TUI SHALL continue running with in-memory state for the session and show one notice that states the state files are unavailable.

### Requirement 16: Feature parity tracking

**User Story:** As a maintainer, I want an explicit parity record, so that I can verify no benchmark capability is missed.

#### Acceptance Criteria

1. THE TUI_Scope SHALL include exactly one Parity_Matrix document that contains one row for each Reference_TUI capability and one row for each Web_App capability named in Requirements 1 to 15 of this document, and each row SHALL have a unique row identifier, a capability description, a source (Reference_TUI or Web_App), and a mapping.
2. THE Parity_Matrix SHALL give every row a mapping to at least one of the following: a TUI requirement number from this document, the name of an automated test, or an exclusion with a written reason of 20 to 500 characters.
3. WHEN the parity check runs, THE parity check SHALL read the Parity_Matrix, verify every row against criteria 1 and 2, and exit with status 0 if all rows pass.
4. IF one or more rows have no mapping, a duplicate row identifier, or an exclusion reason outside 20 to 500 characters, THEN THE parity check SHALL exit with a non-zero status and print the row identifier of each failing row and the rule it failed.
5. IF a row maps to a requirement number that does not exist in this document or to an automated test name that the test suite does not contain, THEN THE parity check SHALL exit with a non-zero status and print the row identifier and the unresolved reference.
6. THE Parity_Matrix SHALL describe Reference_TUI capabilities by function and SHALL NOT contain any Forbidden_Term.
7. WHEN the parity tests load the same fixture sessions in the TUI and the Web_App, or load a shared fixture, THE TUI SHALL produce the same sequence of Timeline row types, the same tool display labels, and the same set of navigation destinations as the Web_App for every fixture session, and any difference SHALL fail the test and identify the fixture session and the differing item.

### Requirement 17: Performance

**User Story:** As a user, I want the TUI to stay responsive during long sessions.

#### Acceptance Criteria

1. WHEN the user runs `bellu tui` and the Core is reachable at the configured address, THE TUI SHALL write the first frame to the terminal within 500 ms, measured from process start, at the 95th percentile over 20 consecutive runs on a machine with at least 4 CPU cores and 8 GB of memory, with the Core responding to each request within 100 ms.
2. WHEN the user opens a session of 1,000 messages, THE TUI SHALL display the newest messages in the Timeline within 1 second of the open action, measured at the 95th percentile over 20 runs, with the Core responding locally.
3. WHILE the assistant streams text, THE TUI SHALL redraw the screen at most 60 times per second, and SHALL display each received text delta within 100 ms of receipt.
4. WHILE the TUI is idle with an open Event_Stream, THE TUI SHALL use less than 2 percent of one CPU core, averaged over a 60-second window in which no key is pressed, no message is streaming, and only `server.heartbeat` events arrive.
5. WHILE a session of 5,000 messages is open in the Session_View, THE TUI SHALL keep its resident memory below 300 MB, measured after the session has loaded and the user has scrolled from the newest message to the oldest and back.
6. WHILE a session of 5,000 messages is open, THE TUI SHALL update the Timeline within 100 ms of each scroll key press, and SHALL show each character typed in the Composer within 100 ms.
7. IF loading a session takes longer than 1 second, THEN THE TUI SHALL show a loading indicator in the Timeline and SHALL continue to accept Composer input and the shortcut to leave the Session_View until loading completes or fails.

### Requirement 18: Forbidden-term exclusion

**User Story:** As the product owner, I want the Bellu Code TUI to carry only Bellu Code naming, so that the product has no reference to the benchmark project's name.

#### Acceptance Criteria

1. THE TUI_Scope SHALL contain no Forbidden_Term in any file content, file name, directory name, Go package path, identifier, configuration key, environment variable name, command-line flag, theme identifier, user-facing string, log message or comment.
2. THE repository SHALL provide a check command that scans the TUI_Scope case-insensitively for the Forbidden_Term and its variants, where the two words of the term are joined by no separator or by one or more consecutive spaces, hyphens or underscores.
3. THE check command SHALL build its search pattern at run time from fragments, so that the check source and its tests do not contain the Forbidden_Term literally.
4. IF the check command finds a match, THEN THE check command SHALL print, for each match, the file path and the line number (or the archive entry name and byte offset for binary content), and SHALL exit with status 1 after scanning all targets.
5. WHEN the check command finds no match and encounters no scan error, THE check command SHALL exit with status 0.
6. WHEN the check command runs in full mode, THE check command SHALL also scan the strings embedded in the compiled `bellu` executable, the output of `bellu tui --help`, and the TUI files in the release archive, in addition to the TUI_Scope.
7. WHEN a change touches the TUI_Scope, THE continuous integration workflow SHALL run the check command in full mode and SHALL block merging if the check command exits with a non-zero status.
8. THE check command SHALL exclude `go.sum` and third-party license notice files in vendored directories from the scan, and SHALL scan every other TUI_Scope file, including `go.mod`.
9. IF a file copied or adapted from the Reference_TUI or another source is added to the TUI_Scope, THEN THE check command SHALL scan that file like any other TUI_Scope file and report each match, so that the continuous integration workflow blocks the change until every identifier and string in the file is renamed.
10. FOR ALL generated strings of the form (any prefix of 0 to 64 characters) + (Forbidden_Term variant) + (any suffix of 0 to 64 characters) placed in a temporary TUI_Scope file, THE check command SHALL report a match (detection property).
11. FOR ALL files in the TUI_Scope that contain no Forbidden_Term variant, THE check command SHALL report no match (no false positives).
12. IF the check command cannot read a target, such as an unreadable file, a missing executable or a failing `bellu tui --help`, THEN THE check command SHALL print the target name and the reason, SHALL continue scanning the remaining targets, and SHALL exit with status 2 when no match was found, or status 1 when any match was found.
13. WHEN the check command runs in fast mode, THE check command SHALL scan only the TUI_Scope source files and SHALL finish within 30 seconds for a TUI_Scope of up to 5,000 files and 100 MB in total.

### Requirement 19: Testing and quality

**User Story:** As a maintainer, I want automated tests for the TUI, so that parity and behavior stay correct as the Core and Web_App change.

#### Acceptance Criteria

1. THE TUI SHALL include unit tests for the Event_Stream reducer (one test per Event_Stream event type listed in the Glossary), theme loading (valid file, missing Theme_Token, invalid JSON), keybinding resolution (default, user override, conflict), Composer editing (insert, delete, cursor movement, undo, redo, kill-and-yank), slash-command and mention parsing, and each Tool_Renderer for every tool name listed in the Glossary plus the generic fallback, in the pending, running, completed and failed states.
2. THE TUI SHALL include golden-frame tests that render the Home_View, the Session_View with each Timeline row type (user message, assistant text, reasoning block, tool call, diff, session error row), and each Dialog, at 80x24 and at 120x40, using a fixed theme, truecolor depth and fixed timestamps, and compare the rendered text and cell styles to stored frames.
3. IF a rendered frame differs from its stored golden frame, THEN THE golden-frame test SHALL fail and report the test name, the terminal size, and the row and column of the first differing cell.
4. THE TUI SHALL include an integration test that starts a Core with a fake provider on a free local port, drives the TUI through a prompt, a tool call, a permission request and a question, and asserts the frame after each step, and the test SHALL complete within 60 seconds or fail with a timeout error naming the step that did not finish.
5. FOR ALL sequences of 1 to 200 Event_Stream events that the Core can emit for one session, applying the sequence to the TUI state, then applying `server.resync` followed by a message reload, SHALL produce the same Timeline as a fresh load of the same session (convergence property), checked over at least 100 generated sequences per run.
6. FOR ALL valid theme files, loading the theme at each Color_Depth (truecolor, 256 colors, 16 colors) SHALL produce a color for every Theme_Token (totality property), checked over at least 100 generated theme files per run.
7. WHEN the repository's Go formatting, lint and `internal/archtest` commands run on the TUI source, THE commands SHALL exit with status zero.
8. IF a TUI package imports an `internal/core` package other than shared API contract types, THEN THE `internal/archtest` check SHALL fail and print the importing package path and the imported package path.
9. WHEN a change touches the TUI_Scope, THE continuous integration workflow SHALL run all TUI tests and the checks in criterion 7, and SHALL block merging if any of them fails.

### Requirement 20: Extended reference TUI parity

**User Story:** As a developer who knows the Reference_TUI, I want the TUI to offer its remaining session, navigation, editing, tab and launch capabilities, so that I can switch to Bellu Code without losing a workflow.

#### Acceptance Criteria

1. WHEN the user runs the find command and enters a non-empty query in the Find_Bar, THE Session_View SHALL highlight every case-insensitive match of the query in the Timeline text and SHALL show the current match number and the total match count (CMD-034).
2. WHEN the user presses the next-match or previous-match key while the Find_Bar has matches, THE Session_View SHALL scroll the current match into view, mark it with a style distinct from the other matches, and wrap from the last match to the first and from the first to the last (CMD-034).
3. IF the query has no match in the Timeline, THEN THE Find_Bar SHALL show a "no matches" indicator and THE Session_View SHALL keep its scroll position (CMD-034).
4. WHEN the user presses `esc` in the Find_Bar, THE Session_View SHALL remove all match highlights and return focus to the Composer (CMD-034).
5. WHEN the user runs the jump-to-message command, THE TUI SHALL open a Dialog that lists each user message of the session with its first line truncated to the Dialog width, and WHEN the user selects an entry, THE Session_View SHALL scroll that message to the top of the Timeline and close the Dialog (CMD-033, DLG-018).
6. WHEN the user runs the next-user-message or previous-user-message command, THE Session_View SHALL scroll the nearest user message after or before the first visible row to the top of the Timeline (CMD-043).
7. IF no user message exists in the requested direction, THEN THE Session_View SHALL keep its scroll position (CMD-043).
8. WHEN the user presses the line-up or line-down scroll key, THE Session_View SHALL scroll the Timeline by exactly one terminal row, clamped to the first and last row (CMD-031).
9. WHEN the user runs the copy-session-id command, THE TUI SHALL copy the session identifier through the clipboard path of Requirement 12.9 and SHALL show a confirmation toast (CMD-044).
10. WHEN the user runs the copy-transcript command, THE TUI SHALL copy the plain text of all user and assistant messages of the session, in order, each preceded by a line naming its role, and SHALL show a confirmation toast (CMD-044).
11. WHEN the user presses the cycle-favorite-model key, THE TUI SHALL select the next model in the favorite list after the active model, wrapping from the last to the first, and the reverse key SHALL select the previous one (CMD-010).
12. IF the favorite list holds fewer than 2 models, THEN THE TUI SHALL keep the active model and show an info toast that names the favorites dialog (CMD-010).
13. WHEN the user runs the toggle-light-dark command, THE TUI SHALL switch between the light and dark palette of the active theme, redraw, and save the mode to the `tui` configuration section (CMD-023).
14. IF saving the mode fails, THEN THE TUI SHALL keep the switched mode for the running session and show an error toast that contains the failure reason (CMD-023).
15. WHEN the user runs the connect-provider palette action, THE TUI SHALL open the provider Dialog (CMD-015).
16. WHEN the user runs the list-MCP-servers palette action, THE TUI SHALL open the status Dialog on its MCP server section (CMD-013).
17. WHEN the user runs the subagent-picker command in a session that has child sessions, THE TUI SHALL open a Dialog that lists the child sessions with title and status, and WHEN the user selects one, THE TUI SHALL open that child session in the Session_View (CMD-047).
18. IF the current session has no child session, THEN THE TUI SHALL show an info toast stating that the session has no subagent sessions (CMD-047).
19. WHEN the user runs the toggle-thinking command, THE TUI SHALL advance the Thinking_Mode through `shown`, `collapsed`, `hidden` and back to `shown`, and WHILE the Thinking_Mode is `hidden`, THE Timeline SHALL contain no reasoning-block row (CMD-038).
20. WHILE a Leader_Key sequence is pending, THE Which_Key_Panel SHALL list each second key that completes a sequence together with its action name, within 100 ms of the Leader_Key press (KEY-007).
21. WHEN the pending Leader_Key sequence completes, is cancelled by another key, or reaches its 2-second deadline, THE TUI SHALL remove the Which_Key_Panel (KEY-007).
22. WHEN the user presses the redo key in the Composer, THE Composer SHALL reapply the most recently undone edit (KEY-011).
23. WHEN the user presses a selection key (extend by character, word or line, or select all) in the Composer, THE Composer SHALL extend or set the selection accordingly, and typing or deleting SHALL replace or remove the selected text (KEY-009).
24. WHEN the user presses the buffer-start or buffer-end key in the Composer, THE Composer SHALL move the cursor to the first or last grapheme of the buffer (KEY-009).
25. WHEN the user presses the delete-word-forward key in the Composer, THE Composer SHALL delete from the cursor to the end of the next word and push the deleted text to the kill ring (KEY-010).
26. WHEN the user presses the kill-to-line-start key in the Composer, THE Composer SHALL delete from the start of the current line to the cursor and push the deleted text to the kill ring (KEY-010).
27. WHEN the user presses the fullscreen key while a permission prompt is shown, THE Session_View SHALL show the prompt, including its diff or command, across the full terminal area (KEY-017).
28. WHEN the user presses the fullscreen key again or answers the prompt, THE Session_View SHALL return to the normal layout (KEY-017).
29. WHEN the user runs the stash command with a non-empty Composer, THE TUI SHALL save the Composer text and its attachments to the top of the Stash and clear the Composer (PRM-012, DLG-022).
30. WHEN the user runs the stash-list command, THE TUI SHALL open a Dialog that lists the Stash entries, newest first, with the first line of each entry and its age, and WHEN the user selects an entry, THE TUI SHALL restore its text and attachments into the Composer and remove the entry from the Stash (DLG-022).
31. WHEN the user deletes an entry in the stash Dialog, THE TUI SHALL remove that entry from the Stash and keep the order of the other entries (DLG-022).
32. THE TUI SHALL keep at most 50 Stash entries, SHALL drop the oldest entry when a 51st is saved, and SHALL persist the Stash across restarts (DLG-022).
33. WHEN the user opens the details of an error row or an error toast, THE TUI SHALL open a Dialog that shows the full error message, the error name, the HTTP status when present, and the provider response body when present, and SHALL offer a copy action for that text (DLG-025).
34. WHEN the user presses the provider-list shortcut in the model Dialog, THE TUI SHALL replace the model Dialog with the provider Dialog (DLG-008).
35. WHILE more than one session is open, THE Session_View SHALL show a Session_Tab strip with one numbered tab per open session and SHALL mark the active tab (RTE-004).
36. WHEN the user presses the Leader_Key followed by a digit from 1 to 9, THE TUI SHALL activate the Session_Tab with that number (CMD-006).
37. IF no Session_Tab has the pressed number, THEN THE TUI SHALL keep the active tab and show an info toast naming the number (CMD-006).
38. WHEN the user runs the next-tab or previous-tab command, THE TUI SHALL activate the following or preceding Session_Tab, wrapping at the ends (CMD-007).
39. WHEN the user runs the close-tab command, THE TUI SHALL close the active Session_Tab, activate the tab that was to its right or, when none exists, the tab to its left, and open the Home_View when no tab remains (CMD-007).
40. WHEN the user runs the reopen-tab command, THE TUI SHALL reopen the most recently closed Session_Tab, up to the last 10 closed tabs (CMD-007, RTE-004).
41. WHERE terminal title updates are enabled, THE TUI SHALL set the terminal title to `Bellu Code` on the Home_View and to `Bellu Code | <session title>` in the Session_View, truncated to 80 characters (CMD-029).
42. WHEN the user runs the toggle-terminal-title command, THE TUI SHALL enable or disable title updates, save the choice to the `tui` configuration section, and WHEN disabling, restore the title the terminal had at launch (CMD-029).
43. WHEN the user runs the suspend command on a platform that supports job control, THE TUI SHALL restore the terminal, stop the process with `SIGTSTP`, and on resume re-enter the alternate screen and redraw the current view (CMD-028).
44. IF the platform does not support job control, THEN THE TUI SHALL show an info toast stating that suspend is unavailable and SHALL keep running (CMD-028).
45. WHEN the user runs the open-documentation command, THE TUI SHALL open the Bellu Code documentation URL in the default browser, and IF opening fails, THEN THE TUI SHALL show the URL in a toast (CMD-026).
46. WHEN the TUI exits with a session open and standard output is a terminal, THE TUI SHALL restore the terminal and then print the line `Resume this session with: bellu tui --session <id>` to standard output (LCH-016).
47. IF the TUI exits without an open session or standard output is not a terminal, THEN THE TUI SHALL print no resume line (LCH-016).
48. WHERE the user passes `-c`, `-s <id>` or `-p <text>`, THE TUI SHALL behave exactly as for `--continue`, `--session <id>` or `--prompt <text>` respectively, including the validation of Requirement 1 (LCH-005).
49. WHERE the user passes a positional argument, THE TUI SHALL use that directory as the project directory (LCH-001).
50. IF the positional argument is not an existing directory, THEN THE TUI SHALL print the path and the reason to standard error and exit with a non-zero status before connecting to the Core (LCH-001).
51. WHERE the user passes `--print-logs`, THE TUI SHALL write each log record also to standard error, and WHILE the alternate screen is active, THE TUI SHALL hold those records and write them after the terminal is restored (LCH-011).
52. IF the working directory of an opened session does not exist, THEN THE TUI SHALL show a screen that names the missing path and offers to choose another directory or return to the Home_View, and SHALL NOT start tool calls for that session (RTE-006).
53. WHEN the user opens an image attachment, THE TUI SHALL open a Dialog that shows the image as a Half_Block_Preview scaled to fit the Dialog while keeping the aspect ratio, and SHALL use the terminal graphics protocol instead only WHERE the terminal reports support for it (DLG-020).
54. IF an image attachment cannot be decoded, THEN THE Dialog SHALL show the file name, the media type and the size in bytes instead of a preview (DLG-020).
55. THE Parity_Matrix SHALL keep LCH-010 (auto-approve flag) excluded with the reason that bypassing the permission prompts conflicts with Requirement 8, and SHALL keep CMD-012 (usage limits) excluded with the reason that the Core_API does not expose usage limits.

### Requirement 21: Closing partial parity

**User Story:** As a terminal user, I want every capability that the Parity_Matrix still marks `partial` to work the way it works in the reference TUI or the Web_App, drawn in the Bellu look, so that I do not need another client for any of it.

All user interface elements in this requirement are drawn with Bellu_Theme tokens (`primary` is `#FF4A23`) and carry no color of the reference TUI. Where a criterion depends on Core data, it names the Core_API endpoint it uses; every endpoint named here exists in `api/openapi.json` or in the experimental routes already allowlisted in `internal/tui/api/openapi_coverage_test.go`, and this requirement adds no Core endpoint. Where the Core_API offers no endpoint for a capability, the criterion states what the TUI keeps locally. Each criterion ends with the Parity_Matrix row it closes.

Criteria by group: 21.1 to 21.16: tabs, navigation and pending badges; 21.17 to 21.30: terminal panel and job tabs; 21.31 to 21.40: Diff_Viewer; 21.41 to 21.59: Composer, prompt footer, variants and queue; 21.60 to 21.79: dialogs; 21.80 to 21.89: Timeline; 21.90 to 21.101: mouse, keys and the action registry; 21.102 to 21.124: theme, screens, update, reload and setting toggles; 21.125 to 21.151: Web_App pages; 21.152 to 21.161: launch, notifications and the MCP sidebar section.

#### Acceptance Criteria

1. WHEN the user runs the stats action, THE TUI SHALL replace the Session_View area with a Route_Screen titled `Stats` that shows the user and assistant message counts, the input, output, reasoning, cache read and cache write token counts, the cost and the model returned by `GET /api/session/{id}/stats`, drawn with Bellu_Theme tokens `text-strong` for values and `text-weak` for labels (RTE-003)
2. WHEN the user presses the cancel key on the Stats Route_Screen, THE TUI SHALL return to the Session_View with the Timeline scroll position and the Composer text unchanged (RTE-003)
3. WHEN the user runs the diff action, THE TUI SHALL open the Diff_Viewer as a Route_Screen that fills the Session_View area instead of a Dialog (RTE-003)
4. IF the TUI is asked to show a Route_Screen whose identifier it does not provide, including an identifier that names a plugin screen, THEN THE TUI SHALL show a Route_Screen with the text `Screen not found: <identifier>` in the `error` token and a `Back to Home` action that opens the Home_View (RTE-003)
5. WHERE the preference `tui.gallery` is true, THE Command_Palette SHALL list the action `Component gallery`, and WHEN the user runs it, THE TUI SHALL open a Route_Screen that shows one sample of each shared component (the four toast variants, the spinner, the Session_Tab strip, the pending badge, the five severity tokens, a diff hunk, the Which_Key_Panel and the Error_Screen) drawn with Bellu_Theme tokens (RTE-003)
6. WHEN a Session_Tab that is not the active tab receives `session.idle` after a turn, THE TUI SHALL give that tab an Unread_Mark of kind `activity` drawn in the `primary` token, and WHEN it receives `session.error`, THE TUI SHALL give that tab an Unread_Mark of kind `error` drawn in the `error` token (RTE-004, CMD-007)
7. WHEN the user activates a Session_Tab that has an Unread_Mark, THE TUI SHALL remove the mark from that tab (RTE-004)
8. WHEN the user runs the next-unread-tab or previous-unread-tab command, THE TUI SHALL activate the next or previous Session_Tab that has an Unread_Mark in tab order, wrapping at the ends, and IF no Session_Tab has an Unread_Mark, THEN THE TUI SHALL keep the active tab and show an info toast `No unread tabs` (RTE-004, CMD-007)
9. WHEN the user activates a Session_Tab by any command other than the history commands, THE TUI SHALL append that tab to the Tab_History, which holds at most 50 entries, SHALL drop the oldest entry when a 51st is appended, and SHALL NOT append an entry equal to the newest entry (RTE-004, CMD-007)
10. WHEN the user runs the tab-history-back or tab-history-forward command, THE TUI SHALL activate the previous or next entry of the Tab_History without appending to it, skipping entries whose tab is closed, and WHEN the user then activates a tab by another command, THE TUI SHALL discard the entries after the current position (RTE-004, CMD-007)
11. THE TUI SHALL draw the Session_Tab strip at the position given by the preference `tui.tabs_position`, whose values are `top`, `bottom` and `side`, with `top` as the default, and for `side` THE TUI SHALL draw a rail 22 cells wide at the left edge of the Session_View that lists one numbered tab per row (RTE-004)
12. THE Command_Palette SHALL list the actions next-unread-tab, previous-unread-tab, tab-history-back and tab-history-forward together with the actions of 20.38 to 20.40, each with its current key (CMD-007)
13. WHEN the user runs the open-recent action, THE TUI SHALL open a Dialog `Open` that lists the 8 sessions with the newest `time_updated` returned by the Core session list under the heading `Recent sessions` and the 8 projects with the newest `time_updated` returned by `GET /api/project` under the heading `Recent projects`, shows the busy mark and the pending badge on each session, and filters both groups as the user types (CMD-005)
14. WHEN the user selects a session in the Open Dialog, THE TUI SHALL open that session in a Session_Tab, and WHEN the user selects a project, THE TUI SHALL make that project current and show the Home_View (CMD-005)
15. IF loading the recent sessions or projects fails, THEN THE Open Dialog SHALL show the failed request in the `error` token and a retry action, and SHALL keep the group that loaded (CMD-005)
16. WHILE a session has pending permission or question requests, THE TUI SHALL show the pending badge with the request count in the `warning` token on that session's Session_Tab, on its row in the Home_View recent list and on its row in the Open Dialog, in addition to the places required by 8.13 (PRQ-007)
17. THE Terminal_Screen SHALL apply the SGR sequences for bold, dim, italic, underline, reverse video, the 16 standard colors, the 256-color palette and 24-bit colors to the cells it draws, and SHALL map the 16 standard colors and the default foreground and background to the Bellu_Theme tokens `surface-base`, `error`, `success`, `warning`, `info`, `syntax-keyword`, `syntax-string`, `text-base`, `text-weak`, and `text-strong` listed in the design, so that the terminal output uses the Bellu palette (SBP-009, WSS-014)
18. THE Terminal_Screen SHALL keep the last 2000 lines that scroll off the top of the screen as scrollback, and WHEN the user presses the page-up key, the page-down key or turns the mouse wheel while the terminal panel has focus, THE TUI SHALL scroll the view through the scrollback, showing a `scrollback N/M` indicator in the `text-weak` token while the view is not at the bottom (SBP-009, WSS-014)
19. WHEN the shell writes output or the user presses any key other than a scroll key while the view is scrolled up, THE Terminal_Screen SHALL return the view to the bottom (SBP-009, WSS-014)
20. WHEN a program switches to the alternate screen (`CSI ? 1049 h`), THE Terminal_Screen SHALL draw that program's screen over the whole terminal panel without scrollback, support absolute cursor addressing, scroll regions, insert and delete of lines and characters and erase in line and in display, and WHEN the program leaves the alternate screen, THE Terminal_Screen SHALL restore the previous screen and its scrollback (SBP-009, WSS-014)
21. WHEN the user presses the terminal full-screen key, THE TUI SHALL draw the terminal panel across the whole terminal area, resize the shell to that size and restore the normal layout and size when the user presses the key again (SBP-009)
22. WHEN the user presses the terminal-toggle key, THE TUI SHALL show the terminal panel when it is hidden and hide it when it is shown, without disconnecting the shell (SBP-009, KEY-015)
23. WHEN the user presses the terminal-select key, THE TUI SHALL open a Dialog that lists the Terminal_Tabs of the session with their numbers and titles, and WHEN the user selects one, THE TUI SHALL show it in the terminal panel and send all keys to it (KEY-015)
24. WHEN the user presses the terminal-close key, THE TUI SHALL close the active Terminal_Tab by closing its WebSocket, which ends its shell, and show the next Terminal_Tab, or hide the panel when none remains (KEY-015)
25. WHEN the user opens the terminal panel, THE TUI SHALL show a tab row with the tabs `Terminals`, `Shells` and `Subagents`, mark the active tab with the `primary` token, and switch tabs with the left and right keys when the tab row has focus (SBP-010)
26. WHEN the user runs the new-terminal action, THE TUI SHALL open another WebSocket to `GET /api/session/{id}/terminal` and add a Terminal_Tab, so that a session can have several Terminal_Tabs whose shells stay connected while their tab is hidden (SBP-010)
27. THE `Shells` tab SHALL list the background shell commands of the session from the Core shell endpoints with their status, command and age, and WHEN the user presses the kill key on a running shell and confirms, THE TUI SHALL call `POST /api/shell/{id}/kill` and show the updated status (SBP-010)
28. THE `Subagents` tab SHALL list the background subagents of the session with their status, and WHEN the user selects one, THE TUI SHALL open its child session (SBP-010)
29. IF the Core rejects a kill request, THEN THE TUI SHALL show the Core error message in an error toast and keep the shell listed (SBP-010)
30. IF the terminal WebSocket closes while a Terminal_Tab is shown, THEN THE TUI SHALL keep the last screen contents visible with a line `Terminal disconnected` in the `error` token and offer to start a new Terminal_Tab (WSS-014)
31. THE Diff_Viewer SHALL show a file tree of the changed files of the session, grouped by directory, with the added and deleted line counts of each file in the `diffAdd` and `diffDelete` tokens, next to the diff of the selected file (SBP-008, KEY-014)
32. THE Diff_Viewer SHALL show every hunk of the selected file with its header line `@@ -a,b +c,d @@` in the `info` token, and SHALL draw the diff unified below 120 columns and split from 120 columns, unless the user toggles the view (SBP-008, KEY-014)
33. WHEN the user presses the next-hunk or previous-hunk key (default `]` and `[`), THE Diff_Viewer SHALL scroll so that the first line of the next or previous hunk of the selected file is at the top of the diff area, and WHEN no further hunk exists in that direction, THE Diff_Viewer SHALL leave the view unchanged (KEY-014)
34. WHEN the user presses the next-file or previous-file key (default `n` and `p`, also `alt+down` and `alt+up`), THE Diff_Viewer SHALL select the next or previous file of the tree and show it from its first line, and WHEN no further file exists, THE Diff_Viewer SHALL leave the selection unchanged (KEY-014)
35. WHEN the user presses the down, up, page-down, page-up, half-page-down, half-page-up, first or last keys, THE Diff_Viewer SHALL scroll the diff by one line, one page, half a page or to the start or end, clamped to the diff length (KEY-014)
36. WHEN the user presses the toggle-view, toggle-file-tree, single-patch, switch-source or full-screen key, THE Diff_Viewer SHALL switch between unified and split, show or hide the file tree, show only the selected file or all files, switch the source, or fill the whole terminal area, respectively (KEY-014)
37. THE Diff_Viewer SHALL offer the sources `Session` (all changes of the session) and `Last turn` (the changes of the last user message, requested with the `message_id` query parameter of `GET /api/session/{id}/diff`), and WHEN the user switches the source, THE Diff_Viewer SHALL reload the file list and keep the selected path when the new source contains it (KEY-014)
38. WHEN the user presses the mark-reviewed key (default `m`) on the selected file, THE Diff_Viewer SHALL toggle the Review_Mark of that file, draw a marked file with a check mark in the `success` token and its name in `text-weak`, and show the count of marked files over the count of files, such as `2/5`, in the header (SBP-008, KEY-014)
39. THE Diff_Viewer SHALL keep Review_Marks for the lifetime of the TUI process, keyed by session id, source and file path, and SHALL remove the Review_Mark of a file when the text of its diff changes (SBP-008)
40. WHEN the user presses the help key in the Diff_Viewer, THE TUI SHALL open a Dialog that lists every Diff_Viewer action with its current key, and WHEN the user presses the close key (default `esc` and `q`), THE TUI SHALL return to the Session_View (KEY-014)
41. WHEN the user presses the clear key in the Composer, THE Composer SHALL remove all text and attachment chips, push the removed text to the undo ring so that the undo key restores it, and leave the Stash unchanged (KEY-016)
42. WHEN the user presses the queue key (default `<leader> return`) with a non-empty Composer while a turn is running, THE Composer SHALL send the prompt to the Core inbox with delivery `queue`, and WHEN the user presses the submit key in the same state, THE Composer SHALL send it with the delivery chosen by Requirement 5, so that both paths remain available (KEY-016)
43. WHEN the user presses the queue key while no turn is running, THE Composer SHALL submit the prompt as a normal prompt (KEY-016)
44. WHEN the user presses the paste key, THE Composer SHALL insert the clipboard text at the cursor, and WHEN the clipboard holds image data and no text, THE Composer SHALL attach the image as described in 21.45 and 21.46 (KEY-016)
45. WHEN the user pastes while the clipboard holds image data, THE TUI SHALL read the image with the platform clipboard command (`wl-paste --type image/png`, `xclip -selection clipboard -t image/png -o`, `pngpaste -` or the PowerShell clipboard API), upload it through `POST /api/session/{id}/upload` as `clipboard-<timestamp>.png`, and show the attachment chip only after the upload succeeds (PRM-008)
46. IF no platform clipboard command can read the image or the upload fails, THEN THE Composer SHALL show an error toast with the reason, show no chip and keep the Composer text (PRM-008)
47. WHILE the Home_View is shown, WHEN the user pastes a path to an image or document or clipboard image data, THE Composer SHALL keep it as a pending attachment chip marked `pending upload` in the `warning` token, and WHEN the user submits, THE TUI SHALL create the session, upload each pending attachment, replace the mark with the normal chip and then send the prompt (PRM-008)
48. IF a pending attachment upload fails after the session was created, THEN THE TUI SHALL open the session, show an error toast with the reason, keep the prompt text and the failed chip in the Composer and not send the prompt (PRM-008)
49. THE Composer SHALL show a footer line below the input that contains the active agent name in the `primary` token, the model name, the variant label when a variant other than the default is selected, and the context usage percent in the `text-weak` token, and SHALL update the line within 100 ms of a change of agent, model, variant or context usage (PRM-016)
50. WHILE the Home_View is shown, THE Composer footer SHALL show the agent name, the model name and the variant label, and SHALL omit the context usage percent (PRM-016)
51. WHEN the user presses the variant-cycle key, THE TUI SHALL select the next level of the supported reasoning levels of the current model in the order default, then each level in Core order, then default again, show an info toast naming the new level, update the Composer footer and send the level with the next prompt as in 6.11 (CMD-014, PRM-016)
52. WHEN the user runs the variant-list action, THE TUI SHALL open a Dialog `Select variant` that lists `Default` and every supported level of the current model, marks the current one, and applies the selected one as the variant-cycle key does (CMD-014)
53. IF the current model supports no reasoning levels, THEN THE TUI SHALL answer the variant-cycle key and the variant-list action with an info toast `No variants for <model>` and keep the selection (CMD-014)
54. WHEN the user opens the Queue_Panel, THE TUI SHALL list the pending inbox items of the session with their position, the first line of their text and their delivery, in the order the Core returns them, showing at most 20 rows and a `+N more` row for the rest (CMD-049)
55. WHEN the user presses the move-up or move-down key on a Queue_Panel item, THE TUI SHALL call `PATCH /api/session/{id}/inbox/{item_id}` with `move` set to `up` or `down` and, after the Core confirms, show the list as the Core returns it, and at the first or last position THE TUI SHALL send no request (CMD-049)
56. WHEN the user presses the cancel key on a Queue_Panel item and confirms, THE TUI SHALL call `DELETE /api/session/{id}/inbox/{item_id}` and remove the row after the Core confirms (CMD-049)
57. IF a Queue_Panel request fails, THEN THE TUI SHALL show the Core error message in an error toast and keep the list as it was, and WHEN the Core reports that the item was already sent, THE TUI SHALL refresh the list (CMD-049)
58. THE preferences SHALL include `tui.paste_summary` (default true), and WHILE it is false, THE Composer SHALL insert pasted text verbatim instead of collapsing text over `PasteChipMinLines` lines into a paste chip (CMD-030)
59. THE preferences SHALL include `tui.file_context` (default true), and WHILE it is false, THE Composer SHALL send `@` file references as plain path text instead of file parts and SHALL NOT show file reference chips (CMD-030)
60. WHEN the user presses the pin key on a session in the session list Dialog, THE TUI SHALL toggle the Pin of that session, save the pinned ids to the file `pins.json` in the TUI data directory, and show the pinned sessions first, in the order they were pinned, under a `Pinned` heading in the `primary` token above the project groups (DLG-006)
61. WHILE a session is pinned, THE TUI SHALL show a pin mark next to it in the session list Dialog and in the sidebar, and IF a pinned session no longer exists, THEN THE TUI SHALL drop its Pin (DLG-006)
62. WHEN the user opens the MCP server Dialog, THE TUI SHALL list every MCP server from `GET /api/mcp` with its status in the tokens `success` (connected), `error` (failed), `warning` (needs authentication) and `text-weak` (disabled) (DLG-015)
63. WHEN the user presses the toggle key on an MCP server, THE TUI SHALL call `POST /api/mcp/{name}/disconnect` for a connected server and `POST /api/mcp/{name}/connect` for a disabled server, show a `connecting` state while the request runs, and show the status the Core returns (DLG-015)
64. IF the connect or disconnect request fails, THEN THE MCP Dialog SHALL show the Core error message on that row in the `error` token and keep the previous status (DLG-015)
65. WHEN the user runs the skill-picker action, THE TUI SHALL open a Dialog `Skills` that lists the skills from `GET /api/skill` with name, description and scope, filtered as the user types, and WHEN the user selects a skill, THE TUI SHALL activate it through `POST /api/session/{id}/skill` and show a toast naming the skill (DLG-016)
66. IF no session is open when the user selects a skill, THEN THE TUI SHALL insert `/<skill name> ` into the Home_View Composer instead of calling the Core (DLG-016)
67. WHEN the user runs the fork action, THE TUI SHALL open a Fork Dialog that lists `Full session` and then every user message of the session that is not hidden by a staged revert, newest first, with the first line of its text and its time (DLG-018)
68. WHEN the user selects an entry in the Fork Dialog, THE TUI SHALL call `POST /api/session/{id}/fork` with the message id (or none for the full session), open the forked session, restore the text of the selected user message into its Composer, and show a success toast `Forked session` (DLG-018)
69. IF the fork request fails, THEN THE TUI SHALL close the Fork Dialog and show the Core error message in an error toast (DLG-018)
70. WHEN the user activates a shell tool row or a shell in the `Shells` tab, THE TUI SHALL open the Shell_Output_Dialog with the command, the status and the output read from `GET /api/shell/{id}/output`, showing at most the last 64 KiB and the line `earlier output omitted` when more exists (DLG-019)
71. WHILE the shell shown in the Shell_Output_Dialog is running, THE Dialog SHALL poll the output every 1 second and append new output, and WHEN the shell exits, THE Dialog SHALL show the exit status and stop polling (DLG-019)
72. WHEN the user presses the copy-command or copy-output key in the Shell_Output_Dialog, THE TUI SHALL copy the command or the displayed output to the clipboard and show `Copied` in the Dialog footer (DLG-019)
73. WHEN the user runs the export action, THE TUI SHALL open an Export_Options Dialog with the choices format (`markdown` or `json`), include thinking, include tool details and include timestamps, whose initial values are the values used for the last export, and a `Export` action (DLG-021)
74. WHEN the user confirms the Export_Options Dialog, THE TUI SHALL read `GET /api/session/{id}/export`, write the file with the chosen options to the TUI export directory, and open an Export_Result Dialog that shows the file path, the size in bytes and the actions `Copy path` and `Close` (DLG-021)
75. IF writing the export file fails, THEN THE TUI SHALL show the reason in an Export_Result Dialog in the `error` token and keep the chosen options (DLG-021)
76. WHEN the user runs the workspaces action, THE TUI SHALL open a Dialog that lists the worktrees of the current project from `GET /api/worktree` with branch, head and folder, marks the worktree of the current session, and WHEN the user selects one, THE TUI SHALL set the session folder through `PATCH /api/session/{id}/directory` (DLG-023)
77. WHEN the user runs the create-worktree action, THE TUI SHALL open a Worktree_Name_Dialog whose input accepts a name, offers a `generate name` action that fills a random two-word name, converts the name to lower case with every run of characters other than letters and digits replaced by one hyphen and no leading or trailing hyphen, uses a generated name when the converted name is empty, and calls `POST /api/worktree` with that branch name (DLG-023)
78. WHEN the user presses the remove key on a worktree and confirms, THE TUI SHALL call `POST /api/worktree/remove` with the folder, and IF the Core reports uncommitted changes, THEN THE TUI SHALL ask for a second confirmation naming the changes and call it again with `force` set to true only after the user confirms (DLG-023)
79. IF a worktree request fails, THEN THE TUI SHALL show the Core error message in an error toast and keep the worktree list unchanged (DLG-023)
80. THE Timeline SHALL give every row an Anchor with the identifier `<message id>/<part id>`, where a row for a whole message uses the part id `message` (TLN-018)
81. WHEN the TUI is asked to go to an Anchor that exists in the Timeline, THE Session_View SHALL expand any collapsed group that contains it and scroll so that the Anchor row is the first visible row, and IF the Anchor does not exist, THEN THE Session_View SHALL leave the scroll offset unchanged and show an info toast `Message not found` (TLN-018)
82. WHEN the user selects an error toast action `Go to error` or a pending prompt notice `Go to request`, THE Session_View SHALL go to the Anchor of the failing row or of the request row (TLN-018)
83. WHEN the user runs the jump-to-last-user-message action, THE Session_View SHALL scroll so that the last user message is the first visible row, and IF the Timeline has no user message, THEN THE Session_View SHALL leave the scroll offset unchanged (TLN-018, CMD-043)
84. THE Timeline SHALL render reasoning blocks through the markdown renderer with the syntax tokens of Bellu_Theme recolored to the `text-weak` token for the foreground, so that code, emphasis and headings inside reasoning keep their markdown styling in one muted color distinct from assistant text (TLN-023)
85. THE preferences SHALL include `tui.markdown_source` (default false), and WHEN the user runs the toggle-markdown-source action, THE TUI SHALL switch it, save it and redraw the Timeline (TLN-025)
86. WHILE `tui.markdown_source` is true, THE Timeline SHALL show the text of user and assistant messages and reasoning blocks exactly as the Core returned it, wrapped at the Timeline width, with no markdown rendering, and WHILE it is false, THE Timeline SHALL render markdown as in 4.3 (TLN-025)
87. WHEN a todo tool call has completed, THE todo Tool_Renderer SHALL show the heading `# Todos` and one row per item with the markers `[✓]` for completed, `[•]` for in progress, `[-]` for cancelled and `[ ]` for pending, the in-progress row in the `warning` token, the other rows in `text-weak`, and the text of a cancelled row struck through (WSS-007)
88. WHILE a todo tool call has not completed, THE todo Tool_Renderer SHALL show one inline row with the label of the call (WSS-007)
89. THE subagent Tool_Renderer SHALL show one row `<Agent> Subagent — <description> · <model> · $<cost>` with model and cost read from the part metadata and omitted when absent, followed by an `Open session` action when a child session exists, and WHEN the user is in a child session, THE TUI SHALL offer a `Back to parent` action that opens the parent session at the Anchor of the subagent row (WSS-007)
90. WHEN the user drags the mouse over the Timeline, THE TUI SHALL highlight the dragged cells with the `border-weak-base` background token, and WHEN the user releases the button, THE TUI SHALL copy the selected text to the clipboard as in 12.9 and show a `Copied` toast (KEY-022)
91. THE TUI SHALL exclude the row gutter, the borders and the line-number columns from the copied text, join the selected lines with line breaks and remove trailing spaces of each line (KEY-022)
92. WHEN the user clicks the Composer, the Timeline, the sidebar or the terminal panel, THE TUI SHALL give keyboard focus to that pane and mark the focused pane with the `primary` token on its border, and WHEN the user clicks a Dialog, THE TUI SHALL keep the Dialog focus (KEY-022)
93. WHEN the user presses the focus-left key or the focus-right key (default `<leader> '` and `<leader> "`, because `<leader> left` and `<leader> right` are the tab keys), THE TUI SHALL move keyboard focus to the Session_View or to the right pane respectively (KEY-022)
94. THE preferences SHALL include `tui.scroll_acceleration` (default false), and WHILE it is true, THE TUI SHALL scroll the Timeline and Dialog lists by a number of rows that starts at 1 and increases with the wheel events received within 150 ms of each other, up to at most 3 times `tui.scroll_speed` rows per event, and SHALL return to 1 row after 150 ms without a wheel event (KEY-025)
95. WHILE `tui.scroll_acceleration` is false, THE TUI SHALL scroll exactly `tui.scroll_speed` rows per wheel event (KEY-025)
96. WHERE a binding value in the TUI configuration is the string `none`, the boolean `false` or an empty list, THE TUI SHALL unbind that action without reporting an error (KEY-005)
97. WHERE a binding value is an object with the fields `key` and optionally `event`, whose value is `press`, THE TUI SHALL treat it as the string binding `key`, and IF `event` is `release`, THEN THE TUI SHALL report at startup that release events are not supported by the terminal protocol, ignore the entry and keep the default (KEY-005)
98. THE TUI SHALL register a named action for every action listed in `internal/tui/parity/reference_actions.json`, which records the 252 action names of the reference TUI's keybinding configuration (its 253 configuration names without `leader`; three names that carry the reference product name are stored with the prefix `product.`), so that a binding to any of them is accepted in the configuration (KEY-004)
99. WHERE a registered action belongs to a capability the TUI does not provide (plugin management, the debug console, the media viewer and the experiment dialogs), THE TUI SHALL answer the action with an info toast `Not available in Bellu Code: <action>`, and SHALL NOT list the action in the Command_Palette (KEY-004)
100. THE Parity_Matrix report SHALL state the number of registered actions and SHALL fail the check when that number is lower than the number of names in `reference_actions.json` (KEY-004)
101. WHEN the user clicks a toast, THE TUI SHALL dismiss that toast, including a persistent error toast, and SHALL leave the toasts below it in their order (HFS-005)
102. WHEN the user selects the theme `Terminal`, THE TUI SHALL request the terminal palette entries 0 to 15 with OSC 4 and the default foreground and background with OSC 10 and OSC 11, wait at most 200 ms in total, and derive the Theme_Tokens from the answers (THM-007)
103. THE derived theme SHALL take `surface-base` from the terminal background, `text-base` and `text-strong` from the terminal foreground, `error`, `success`, `warning` and `info` from the palette red, green, yellow and blue, `diffAdd` and `diffDelete` from the green and the red mixed 20 percent into the background, and SHALL keep `primary` at `#FF4A23` (THM-007)
104. IF the terminal does not answer the palette query within 200 ms, or a derived text token has a contrast ratio below 4.5 against `surface-base`, THEN THE TUI SHALL use the Bellu_Theme palette that matches the terminal background and show an info toast naming the reason (THM-007)
105. IF a custom theme fails to load, THEN THE TUI SHALL show an error toast titled `Failed to load theme: <name>` with the error message, keep using the previous valid theme and list the theme with the error in the theme Dialog (THM-009)
106. THE preferences SHALL include `tui.theme_mode` with the values `auto`, `light` and `dark` (default `auto`), and WHILE it is `light` or `dark`, THE TUI SHALL use that mode and SHALL ignore the terminal background detection and mode change reports, and WHILE it is `auto`, THE TUI SHALL follow the detected mode (THM-009)
107. THE Command_Palette SHALL list the action `Lock theme mode`, which opens a Dialog with `Auto`, `Light` and `Dark`, marks the current value and saves the choice to `tui.theme_mode` (THM-009)
108. WHEN the TUI starts and the first Core data has not arrived within 500 ms, THE TUI SHALL draw a Startup_Splash that fills the terminal with the Bellu logo in the `primary` token, a spinner and the text `Connecting to the Core…` or `Loading sessions…` in `text-weak`, and SHALL keep it for at least 1 second after drawing it (RTE-005)
109. WHEN the first Core data arrives, THE TUI SHALL replace the Startup_Splash with the Home_View, and IF the data arrives within 500 ms, THEN THE TUI SHALL draw no Startup_Splash (RTE-005)
110. IF the Core cannot be reached while the Startup_Splash is shown, THEN THE Startup_Splash SHALL show the error and the actions `Retry` and `Quit` (RTE-005)
111. IF a panic occurs in the update or view code outside a Timeline row, THEN THE TUI SHALL draw the Error_Screen that shows the title `Bellu Code crashed`, the error message and the scrollable stack trace, using only the fixed Bellu palette (`#FF4A23` primary, `#FFFFFF` or `#0A0A0A` background by mode) and not the theme state (RTE-007)
112. THE Error_Screen SHALL offer the actions `Copy report` (key `c`), `Restart` (key `r`) and `Quit` (key `q`), where `Copy report` copies the version, operating system, terminal name, message and stack trace to the clipboard and shows `Copied` or `Copy failed`, and `Restart` rebuilds the model from the Core and shows the Home_View (RTE-007)
113. WHEN the user quits from the Error_Screen, THE TUI SHALL restore the terminal and then print the log file path as in 14.4 (RTE-007)
114. IF a panel, page or Route_Screen fails to load, THEN THE TUI SHALL show a Diagnostics_Screen section that lists the failed request method and path, the HTTP status, the Core error message, the Core version and the time, and the actions `Retry` and `Copy diagnostics` (RTE-013)
115. WHEN the user runs `Copy diagnostics`, THE TUI SHALL copy the listed values as plain text to the clipboard, containing no credential value, and show `Copied` (RTE-013)
116. WHEN the user runs the update action, THE TUI SHALL open an Update Dialog that shows the installed version and the latest version the TUI knows from the update banner state, and the states `checking`, `available`, `current`, `installing`, `installed` and `failed` (CMD-019)
117. WHEN the user selects `Update` in the Update Dialog while a newer version is available, THE TUI SHALL run `bellu update` as a child process of the TUI executable, show its output lines in the Dialog and show the state `installed` with the actions `Restart` and `Skip` when it exits with status 0 (CMD-019)
118. IF `bellu update` exits with a non-zero status, THEN THE Update Dialog SHALL show the state `failed` with the last 10 output lines in the `error` token and offer `Retry` (CMD-019)
119. WHEN the user selects `Restart` in the Update Dialog, THE TUI SHALL exit and print the resume line of 20.46, and WHEN the user selects `Skip`, THE TUI SHALL hide the update banner for the rest of the process (CMD-019)
120. WHEN the user runs the reload-configuration action, THE TUI SHALL read `GET /api/config`, reload the TUI preference file and the keybinding overrides from disk, apply them to every open view and Dialog within 1 second, and show a success toast `Configuration reloaded` (CMD-021)
121. IF reloading fails or a keybinding entry is invalid, THEN THE TUI SHALL show the reason in an error toast and keep the values in use before the reload (CMD-021)
122. THE preferences SHALL include `tui.animations` (default true), and WHILE it is false, THE TUI SHALL draw spinners as one static glyph and show streamed text without reveal smoothing (CMD-030)
123. THE preferences SHALL include `tui.diff_wrap` (default true), and WHILE it is false, THE TUI SHALL draw long diff lines without wrapping and allow horizontal scrolling of the diff (CMD-030)
124. THE Command_Palette SHALL list the actions `Toggle animations`, `Toggle file context`, `Toggle diff wrapping` and `Toggle paste summary`, each titled `Enable ...` or `Disable ...` from the current value, and WHEN the user runs one, THE TUI SHALL write the value with the preference mechanism of Requirement 15 and show an error toast when writing fails (CMD-030)
125. WHEN the user changes the status of a finding on the findings page, THE TUI SHALL send `POST /api/experimental/findings/{id}/status` with one of the statuses `open`, `in_progress`, `resolved`, `ignored`, `accepted_risk` and `completed`, and after the Core confirms, show the status the Core returns (WNV-008)
126. THE findings page SHALL offer the filters severity, status, type, category, source and project, send the values the Core filters on as query parameters of `GET /api/experimental/findings` with `limit` set to 500 and the sort `-last_seen` unless changed, and apply the filters search text, package URL, ecosystem and file to the loaded rows, as the Web_App does (WNV-008)
127. WHEN the Core returns a cursor with a page of findings, THE findings page SHALL show a `Load more` row, and WHEN the user selects it, THE TUI SHALL request the next page with `cursor`, append the rows and keep the selection (WNV-008)
128. THE findings page SHALL group rows by status (order in progress, open, accepted risk, ignored, completed, resolved), by severity or not at all, with the Web_App default `status`, and show the group name and count in a heading (WNV-008)
129. IF a status change fails, THEN THE findings page SHALL show the Core error message in an error toast and keep the previous status (WNV-008)
130. THE BOM page SHALL show the tabs `SBOM`, `AI-BOM` and `Cloud-BOM`, switch them with the left and right keys, load a tab when it is first shown from `/api/experimental/sbom`, `/api/experimental/bom/ai` and `/api/experimental/bom/cloud`, and show the components of the active tab with a search field (WNV-009)
131. WHEN the user selects a component, THE BOM page SHALL show its type, version, licenses, locations and the BOM findings that name it, with severity in the severity tokens (WNV-009)
132. IF the Core answers 404 for the AI-BOM or Cloud-BOM route, THEN THE BOM page SHALL show `<tab> is not enabled` for that tab and keep the other tabs usable (WNV-009)
133. WHEN the user selects `Scan` on a project of the scanners page, THE TUI SHALL start a scan with `POST /api/experimental/scans`, show its progress from `GET /api/experimental/scans/{id}/events`, and WHEN the user selects `Cancel`, THE TUI SHALL send `POST /api/experimental/scans/{id}/cancel` (WNV-010)
134. WHEN the user toggles auto-scan on a project, THE TUI SHALL send `PUT /api/experimental/scans/projects/{id}/auto-scan` and show the value the Core returns (WNV-010)
135. WHEN the user adds or removes a scan root with a path prompt, THE TUI SHALL send `POST /api/experimental/scans/roots` or `DELETE /api/experimental/scans/roots` and reload the project list (WNV-010)
136. IF a scanners request fails, THEN THE scanners page SHALL name the page and the request in the failure message in the `error` token, keep the data shown and offer retry, as in 10.11 (WNV-010)
137. WHEN a page load fails, THE TUI SHALL show, in addition to the page name and the retry key of 10.11, the Diagnostics_Screen section of 21.114 and 21.115, and WHEN an error toast, a panel or a page names a failed request, THE TUI SHALL show the same request line (method, path, status) (WNV-014)
138. THE Customize page SHALL show the tabs `All`, `Plugins`, `MCPs`, `Skills`, `Subagents`, `Rules`, `Commands` and `Hooks` in the Web_App order, and the `All` tab SHALL list every kind with its scope (WNV-007)
139. THE `Plugins` tab SHALL list the plugins from `GET /api/plugin` with status, and WHEN the user toggles one, THE TUI SHALL write `plugins.<name>.enabled` through the Core config endpoint (WNV-007)
140. THE `Rules` tab SHALL list the paths in `instructions` of the Core config and the line `AGENTS.md in the project is always read`, and THE `Hooks` tab SHALL list the `hooks` of each plugin returned by `GET /api/plugin`, and show the text `No hooks. Hooks come from plugins or are compiled into Bellu Code.` when none exist (WNV-007)
141. WHEN the user selects `Sign in` on an MCP server that needs authentication, THE TUI SHALL start `POST /api/mcp/{name}/auth`, show the URL and code it returns as in 11.5, and refresh the server status when the login completes (WNV-007)
142. WHEN the user selects `Edit` on a skill, THE TUI SHALL open the skill file from `GET /api/skill/{name}/file` in the external editor of 5.8, and when the editor exits with changes, write it with `PUT /api/skill/{name}/file`, and IF the write fails, THEN THE TUI SHALL show the Core error message and keep the edited file (WNV-007)
143. THE Settings page SHALL list the pages General, Appearance, Models, Providers, Security knowledge graph, Projects, MCP, Plugins, Skills and Saved approvals, in this order, with these labels, which are the labels of the Web_App settings pages (and `internal/tui/fixtures/settings-pages.json`), and Requirement 11.1 is amended accordingly (WST-001)
144. THE General settings page SHALL offer the web search backend with the values `Off`, `Exa` and `Tavily` and `Ask on first use` (unset), written as `websearch` through the Core config endpoint as `false`, `{"provider":"exa"}`, `{"provider":"tavily"}` or removal (WST-001)
145. THE General settings page SHALL offer the formatters setting with the values `Off` (`false`), `Built-in` (`true`) and a list of custom entries, where each entry has a name, a command, the extensions and a disabled flag, written as `formatters` through the Core config endpoint (WST-001)
146. IF the Core rejects a `websearch` or `formatters` value, THEN THE General settings page SHALL show the Core error message next to the field and keep the previous value, as in 11.11 (WST-001)
147. THE Home_View SHALL read `GET /api/setup/status` and show `Setup <done> of 3` with the three steps provider, intel and project, each marked done in the `success` token or pending in `text-weak`, where `<done>` is the `done` value returned by the Core (WNV-002)
148. WHEN the Core reports `finished` or `dismissed` as true, THE Home_View SHALL hide the setup status, and IF the request fails, THEN THE Home_View SHALL show the setup status line of 3.12 without the count (WNV-002)
149. THE sidebar SHALL list the projects from `GET /api/project` as rows, mark the current project with the `primary` token, and show under each expanded project the sessions of that project from `GET /api/session` with the `project` query parameter, with the busy mark and the pending badge (WNV-004)
150. WHEN the user selects a project row, THE TUI SHALL expand or collapse it, and WHEN the user selects a session row, THE TUI SHALL open that session in a Session_Tab (WNV-004)
151. WHEN the user presses the new-session key on a project row, THE TUI SHALL create a session in that project through `POST /api/session` and open it (WNV-004)
152. WHEN the TUI exits and `bellu update` has installed a newer version while the TUI was running, THE TUI SHALL print after the resume line the line `Version <new> was installed. Restart to use it.` (LCH-016)
153. IF the installed version cannot be read at exit, THEN THE TUI SHALL print no version line (LCH-016)
154. WHERE the preference `tui.attention.sound` is true, THE TUI SHALL play a sound for the events `done`, `question`, `permission`, `error` and `subagent_done` when the event occurs while the terminal is unfocused, using a short sound file embedded in the binary and played with the platform player (`afplay`, `paplay`, `aplay` or the PowerShell sound player), at the volume in `tui.attention.volume` from 0 to 1 (default 0.5) (PRQ-009)
155. WHERE the preference `tui.attention.when` is `blurred` (default), `focused` or `always`, THE TUI SHALL raise the notification and the sound only while the terminal is unfocused, only while it is focused, or in both states, respectively (PRQ-009)
156. WHILE the terminal is unfocused and a permission or question request is pending, THE TUI SHALL prefix the terminal title with `(!) ` for window attention and send the bell once per request, and WHEN the terminal regains focus or the request is answered, THE TUI SHALL remove the prefix (PRQ-009)
157. IF no sound player is available or the player exits with an error, THEN THE TUI SHALL send the terminal bell instead and continue without an error toast (PRQ-009)
158. WHEN the user sets `tui.attention.sound` to a value other than true or false, or `tui.attention.volume` outside 0 to 1, THE TUI SHALL report the invalid value at startup and keep the default (PRQ-009)
159. WHILE at least one MCP server exists, THE sidebar SHALL show a section `MCP` with one row per server from `GET /api/mcp`, a status dot in the tokens `success` (connected), `error` (failed), `warning` (needs authentication) and `text-weak` (disabled), and the count of connected servers over the count of servers in the section heading (SBP-003)
160. WHEN the user selects an MCP row in the sidebar, THE TUI SHALL open the MCP server Dialog of 21.62 with that server selected (SBP-003)
161. WHEN the Event_Stream reports `permission.requested`, `permission.replied`, `question.asked` or `question.replied`, THE TUI SHALL update the pending badges of 21.16 within 100 ms (PRQ-007)
162. WHEN every criterion of this requirement has a passing test, THE Parity_Matrix SHALL record each of the 52 rows listed in it with the status `same`, with the requirement number `21.<n>` and the test names in its mapping, and THE parity report SHALL list no row of this requirement as `partial`

### Requirement 22: Building the missing parity rows

**User Story:** As a terminal user, I want the capabilities that the Parity_Matrix still marks `missing` and that Bellu Code can support to work the way they work in the reference TUI, drawn in the Bellu look, so that I do not need another client for them.

All user interface elements in this requirement are drawn with Bellu_Theme tokens (`primary` is `#FF4A23`) and carry no color of the reference TUI. This requirement adds no Core endpoint. Where a criterion depends on Core data, it names the Core_API operation or the schema field it reads; each one exists in `api/openapi.json`. Where the Core offers no operation for a capability, the criterion states what the TUI keeps locally, and the exclusions list below states what is not built. Each criterion ends with the Parity_Matrix row it closes. Criteria by group: 22.1 to 22.17: commands and preferences; 22.18 to 22.20: Media_Gallery; 22.21 to 22.29: Timeline footer, speed, notices and images; 22.30 to 22.36: links, math and diagrams; 22.37 to 22.41: tool rows and the code-mode dialog; 22.42 to 22.45: motion; 22.46 to 22.50: sidebar width and focus; 22.51 to 22.58: Composer_Job_Tabs, diff menu and Key_Sequences; 22.59 to 22.67: sidebar footer, path menu, header menu and workspace moves; 22.68 to 22.75: new-session location, tab settings and completion; 22.76: closure.

#### Acceptance Criteria

1. THE preferences SHALL include `tui.submit_scroll` with the values `bottom` and `keep` (default `bottom`), and THE Settings page and the Command_Palette SHALL offer it as `Scroll on send` with the labels `jump to latest` and `keep position` (CMD-050)
2. WHEN the user sends a prompt while `tui.submit_scroll` is `bottom`, THE Timeline SHALL scroll to the newest row and resume following the bottom, and WHILE it is `keep`, THE Timeline SHALL leave the scroll position unchanged, as 4.7 does for a reader who scrolled up (CMD-050)
3. THE preferences SHALL include `tui.scrollbar` (default false), and THE Command_Palette SHALL list the action `Toggle session scrollbar`, titled `Show session scrollbar` or `Hide session scrollbar` from the current value, whose handler writes the value with the preference mechanism of 21.124 (CMD-039)
4. WHILE `tui.scrollbar` is true and the Timeline content is taller than its viewport, THE Timeline SHALL reserve the right-most 2 columns of its area, leave one blank column, and draw the Scrollbar in the last column, with a track of `│` in the `border-weak-base` token and a thumb of `┃` in the `text-weak` token, where the thumb length is the viewport height times the viewport height over the content height rounded, at least 1 row, and the thumb position follows the scroll offset so that the thumb touches the top at offset 0 and the bottom at the last offset (CMD-039)
5. WHILE the Timeline content fits the viewport or `tui.scrollbar` is false, THE Timeline SHALL reserve no column and draw no Scrollbar, and WHEN the user clicks on the Scrollbar track, THE Timeline SHALL scroll by one page toward the click, and WHEN the user drags the thumb, THE Timeline SHALL scroll in proportion to the drag (CMD-039)
6. THE preferences SHALL include `tui.verbosity` with the values `low`, `medium` and `high` (default `medium`), and THE Command_Palette SHALL list the action `Verbosity: <Level>` titled with the current level, whose handler cycles `low`, `medium`, `high` and back to `low` (CMD-041)
7. WHILE the Verbosity_Level is `low`, THE Timeline SHALL replace each run of consecutive tool, reasoning and instruction-load parts of one assistant message with one Activity_Summary row that counts the parts by kind in the order commands, edits, reads, searches, thoughts and other, and WHEN the user presses the expand key on that row, THE Timeline SHALL show the parts it stands for (CMD-041)
8. WHILE the Verbosity_Level is `medium`, THE Timeline SHALL draw the rows as it did before this requirement, and WHILE it is `high`, THE Timeline SHALL draw the same rows with every group of exploration tools, reasoning and compaction expanded (CMD-041)
9. WHEN the user runs the action `Toggle compaction summary`, or clicks the compaction row, THE Timeline SHALL fold or unfold the summary of the lowest compaction row whose summary is shown, drawing `+` when folded and `−` when unfolded in front of the row, and the summary text SHALL come from the `compaction` part of the message (CMD-042)
10. THE action `Toggle compaction summary` SHALL be enabled only while a compaction row with a non-empty summary and a completed state is shown, a running or failed compaction SHALL never fold, and WHEN the Find_Bar matches text inside a folded summary, THE Timeline SHALL unfold it (CMD-042)
11. WHEN the user runs the action `Clear session`, THE TUI SHALL close the active Session_Tab, open the Home_View with an empty Composer, and keep the closed session in the session list, so that the user can open it again (CMD-004)
12. WHEN the TUI shows the Home_View after `Clear session`, THE TUI SHALL keep the agent, model and variant that were active, and SHALL create the new session through `POST /api/session` only when the user sends the first prompt, as the Home_View does for the first prompt (3.8) (CMD-004)
13. WHEN the user runs the action `Clear completed todos` while the todo list of the session has at least one item with the status `completed`, THE TUI SHALL hide the items with the status `completed` from the todo section of the sidebar and from the todo rows of the Timeline, and show an info toast `Completed todos hidden` (CMD-051)
14. THE hidden todo items of 22.13 SHALL be a local filter that does not change the Core todo list, since the Core offers no operation that writes todos, and SHALL end when the Core todo list is replaced by a later todo tool call, when the session is closed, or when the user runs the action `Show completed todos` (CMD-051)
15. WHEN the user runs the action `View debug info` or the slash command `/debug`, THE TUI SHALL open a Dialog `Debug` that lists the TUI version, the Core version from `GET /api/info`, the date and time, the operating system and architecture, the terminal name, color depth and size, the session id, the model, and the request line of the failed request held by the Diagnostics_Screen when there is one, each as a `Label: value` row with the label in `text-weak` (CMD-022)
16. WHEN the user presses the copy key in the Debug Dialog, THE TUI SHALL copy the rows as `Label: value` lines to the clipboard and show a success toast, the Dialog SHALL list no credential, key, token or environment value, and IF `GET /api/info` fails, THEN THE Dialog SHALL show `Core version: unavailable` and the other rows (CMD-022)
17. THE action `Lock theme mode`, the preference `tui.theme_mode` and the rule that `light` or `dark` ignores terminal reports SHALL remain as 21.106 and 21.107 define them, and no further criterion applies to CMD-024 (CMD-024)
18. WHEN the user runs the action `View media`, THE TUI SHALL open the Media_Gallery with every part of the session of type `attachment` or `file` read from the loaded messages of `GET /api/session/{id}/message`, in message order, and for each item show its name, its MIME type, its size when known and, for an `image/*` item that can be decoded, a Half_Block_Preview that fits the Dialog (CMD-048)
19. WHEN the user presses the left or right key in the Media_Gallery, THE TUI SHALL show the previous or next item, wrapping at the ends, show the position as `n/m`, and WHEN the user presses the copy key, THE TUI SHALL copy the item name (CMD-048)
20. WHILE the session has no attachment, THE Command_Palette SHALL list `View media` as disabled, and IF an item cannot be decoded, THEN THE Media_Gallery SHALL show `No preview` for it and keep the other items (CMD-048)
21. WHEN an assistant turn has finished or is interrupted, THE Timeline SHALL draw a Turn_Footer under its last assistant message with the agent name in title case in the `primary` token as 21.49 does, then ` · <model name>`, then ` · <duration>` in `text-weak`, where the duration is the `time_completed` of the last assistant message of the turn minus the `time_created` of the user message that started it, and THE Turn_Footer SHALL be drawn for no turn while its duration is unknown (TLN-015)
22. WHILE the width of the Timeline is below 28 columns, THE Turn_Footer SHALL omit the model, WHILE the width is from 28 to 35 columns, THE Turn_Footer SHALL omit the duration, and WHEN the outcome of the last assistant message is `aborted`, THE Turn_Footer SHALL end with ` · interrupted` (TLN-015)
23. THE preferences SHALL include `tui.turn_summary` with the values `off`, `basic` and `detailed` (default `basic`), and WHILE it is `off`, THE Timeline SHALL draw no Turn_Footer, and WHILE it is `detailed`, THE Turn_Footer SHALL add ` · <n> in · <n> out · <k> tools`, where `in` is the sum of `tokens_input`, `tokens_cache_read` and `tokens_cache_write`, `out` is the sum of `tokens_output` and `tokens_reasoning` of the assistant messages of the turn, and `k` is the number of tool parts of those messages (TLN-015)
24. THE Turn_Footer SHALL show the output speed ` · <n.n> tok/s`, computed as the sum of `tokens_output` and `tokens_reasoning` of the assistant messages of the turn divided by the sum of their `time_completed` minus `time_created` in seconds, since the Core message schema holds no first-token time and so the speed includes the wait for the first token, and SHALL show no speed when either sum is not positive (TLN-024)
25. THE preferences SHALL include `tui.tps` (default true) with the Settings label `Show tokens per second`, and WHILE it is false, THE Turn_Footer SHALL omit the speed, and WHILE `tui.turn_summary` is `off`, THE speed SHALL not be shown (TLN-024)
26. WHEN a message carries a `notice` with the source `subagent`, `shell` or `codemode`, THE Timeline SHALL draw one row `↳ <Actor> finished` in the `info` token for the state `completed`, `! <Actor> failed` in the `error` token for `error` and `! <Actor> cancelled` in the `warning` token for `cancelled`, followed by ` · <description>` in `text-weak` cut to the width, with the actors `Subagent` (or the agent name), `Shell` and `Script` (TLN-016)
27. WHEN a message carries a `notice` with another source, THE Timeline SHALL draw the row `◎ <text>` for the source `goal` and `◈ <text>` for any other source in `text-weak`, and WHEN the user clicks a `subagent` notice row, THE TUI SHALL open the child session named by `notice.session_id` in a Session_Tab, unless text is selected (TLN-016)
28. WHEN a tool part of a finished or running tool call holds an image of a `data:image/` address or base64 content in its `data`, THE Timeline SHALL draw up to 3 Half_Block_Previews in a row under the tool row, each a box twice as wide as it is tall, with a height of one quarter of the terminal height limited to 4 to 8 rows, followed by `+n more` when more images exist, and WHEN the user clicks a preview, THE TUI SHALL open the image Dialog of 20.53 at that image (TLN-019)
29. THE preferences SHALL include `tui.image_preview` (default true), and WHILE it is false, or the Core part holds no decodable image, THE Timeline SHALL draw no preview and the tool row SHALL stay as 4.15 draws it, and an image that fails to decode SHALL show `No preview` in its box (TLN-019)
30. THE Timeline SHALL mark as a Link_Span every address in assistant, user and reasoning text that matches `https://` or `http://` followed by characters other than whitespace, `<`, `>`, quotes and backticks, after removing trailing `)`, `,`, `.`, `;`, `:`, `!`, `?` and `]`, that is a valid URL, and every Core session identifier that starts with `ses_`, except inside inline code and code blocks, and SHALL draw each Link_Span underlined in the `info` token (TLN-022)
31. WHEN the user clicks a URL Link_Span with the left button without moving, without a modifier key and without a text selection, THE TUI SHALL open the address with the browser opener that 11.5 and 12.45 use, and a Link_Span that wraps over lines SHALL open the whole address from any of its cells, and WHEN the opener is missing, THE TUI SHALL show the address in an info toast (TLN-022)
32. WHEN the user clicks a session Link_Span of a session other than the active one, THE TUI SHALL open that session in a Session_Tab, and a session identifier that the loaded session list does not contain SHALL stay plain text (TLN-022)
33. THE Timeline SHALL draw inline math written between single dollar signs or between `\(` and `\)` in one row, with `\frac{a}{b}` as `a/b`, `\sqrt{x}` as `√x`, Greek letter commands as their letters, `^` and `_` with one digit or letter as Unicode superscripts and subscripts where one exists, common operators (`\le`, `\ge`, `\ne`, `\times`, `\cdot`, `\sum`, `\int`, `\infty`) as their symbols, and matrices as `(a, b; c, d)`, and WHILE `tui.markdown_source` is true, THE Timeline SHALL show the source text (TLN-008)
34. THE Timeline SHALL draw a fenced code block whose language is `latex` or `math`, and a block between `$$` lines, as a box of box-drawing characters with the linearized formula of 22.33 inside, in the `text-strong` token with brackets in `text-weak`, and a formula wider than the box SHALL be cut with a `…` marker (TLN-008)
35. THE Timeline SHALL draw a fenced code block whose language is `mermaid` and whose first line starts with `flowchart` or `graph` as boxes with the node labels connected by arrows in box-drawing characters, laid out in the direction `TD` or `LR` within the Timeline width, and one whose first line is `sequenceDiagram` as one column per participant with one arrow row per message (TLN-008)
36. IF a formula or diagram cannot be parsed, exceeds 100,000 source characters or a nesting depth of 256, uses an unsupported diagram type, or lays out wider than the Timeline, THEN THE Timeline SHALL draw the source as the ordinary code block, WHILE a fenced block is still streaming THE Timeline SHALL keep drawing the last version that parsed, and rendering SHALL never raise an error (TLN-008)
37. WHILE a permission request of the session is pending for a tool call that is still running, THE Timeline SHALL draw that tool row in the `warning` token with the glyph `?` instead of the running spinner, and WHEN the request is replied, THE TUI SHALL draw the row as before (TLR-019)
38. THE TUI SHALL link a pending permission request to a tool row by the tool name and the target of the request, because the Core request holds no call identifier, SHALL pick the earliest running tool part of that session whose tool name equals the request `tool` and whose input holds the request `target`, and SHALL mark at most one tool row for each pending request (TLR-019)
39. WHEN the user clicks the header of a `codemode` tool row, or runs the action `Show script details`, THE TUI SHALL open a Dialog titled `execute` with a status and two blocks, `Code` and `Output` (DLG-034)
40. THE `Code` block SHALL show the `code` string of the tool input and THE `Output` block SHALL show the tool output, or the error text in the `error` token, with ANSI sequences removed, JSON output indented, and a line-number gutter, and THE status SHALL read `Receiving code…` while the input streams, `Running` while it runs, and `Completed · <duration>` or `Failed · <duration>` after, where the duration is the `time_updated` minus the `time_created` of the part (DLG-034)
41. WHEN the user presses the up, down, page-up, page-down, home or end key in the code-mode Dialog, THE TUI SHALL scroll its content, and WHEN the user presses `c` or `o`, THE TUI SHALL copy the code or the output and show `✓ copied` in the `success` token (DLG-034)
42. WHILE `tui.animations` is true, THE TUI SHALL draw the loading line of the Startup_Splash and the `installing` line of the Update Dialog with a shimmer, a bright band that crosses the text from left to right in 1200 ms and then repeats, whose brightness is blended from `text-weak` toward `text-strong`, and THE redraw rate of 17.3 SHALL still apply (HFS-008)
43. WHILE `tui.animations` is true, THE TUI SHALL fade a Turn_Footer and a notice row in from the `surface-base` color to their final color over 300 ms when the row first appears (HFS-008)
44. WHILE `tui.animations` is true, THE TUI SHALL draw the spinner of a tool row in one terminal cell by cycling the braille dot patterns of one cell at the interval of 7.3, and WHILE it is false, THE TUI SHALL draw the still glyph `▪` (HFS-008)
45. WHILE `tui.animations` is false, THE TUI SHALL draw no shimmer, no fade and no moving spinner, and SHALL draw the same text in its final color at once (HFS-008)
46. WHILE the sidebar is docked, THE sidebar SHALL have a Pane_Handle on its left edge, drawn as `┃` in the `border-weak-base` token and in the `primary` token while the pointer is over it or a drag is under way, 2 cells wide as a click target (SBP-011)
47. WHEN the user presses the left button on the Pane_Handle and moves the pointer, THE sidebar SHALL take the width from the pointer column, clamped to at least 24 and at most the smaller of 60 and the terminal width minus 44, redraw while the pointer moves, and keep following the pointer after it leaves the handle until the button is released (SBP-011, KEY-018)
48. WHEN the user presses the Pane_Handle twice within 300 ms without moving, THE sidebar SHALL return to the default width of 32, and WHEN a drag ends, THE TUI SHALL save the width in `layout.json` in the TUI data directory with the atomic write of 15.9 and read it at the next start (SBP-011)
49. WHEN the terminal is resized so that the clamp range of 22.47 changes, THE sidebar SHALL re-clamp its saved width without writing the file, and WHEN the terminal is too narrow to dock the sidebar, THE TUI SHALL draw the overlay sidebar of 10.3 and no Pane_Handle (KEY-018)
50. WHILE a drag of the Pane_Handle is under way, THE root SHALL draw the sidebar edge in the `primary` token as 21.92 does for a focused pane, and the keys SHALL keep going to the pane that held the focus before the drag, which the focus keys of 21.93 change as before (KEY-018)
51. WHEN the user runs the action `Show jobs` (default key `<leader> j`), THE Session_View SHALL draw the Composer_Job_Tabs above the Composer, with the tabs `Subagents`, `Shells`, `Jobs` and `Terminals`, the active tab in bold `text-strong` and the others in `text-weak`, and a `esc` close hint on the right (KEY-019)
52. WHEN the Composer_Job_Tabs are open, THE TUI SHALL switch to the previous or next tab with the left and right keys, wrapping, close the row with `esc`, and open on the first tab that has busy items in the order `Subagents`, `Jobs`, `Shells`, `Terminals`, or on `Subagents` when none is busy, and the row SHALL list only the tabs that have items (KEY-019)
53. THE `Subagents` tab SHALL list the child sessions from `GET /api/session/{id}/background` with the agent, select with up and down and open with enter, and interrupt with `POST /api/session/{id}/interrupt` for the child session on `ctrl+d`, THE `Shells` tab SHALL list `GET /api/shell` for the session with view-output on enter and kill on `ctrl+d` through `POST /api/shell/{id}/kill`, THE `Jobs` tab SHALL list the running `codemode` tool parts with enter opening the Dialog of 22.39, and THE `Terminals` tab SHALL list the Terminal_Tabs of 21.26 with enter selecting one (KEY-019)
54. WHEN the user presses the right mouse button on a file in the Diff_Viewer file tree or on a file heading, or presses the menu key (default `.`), THE Diff_Viewer SHALL open a one-column menu at the pointer position, clamped to the terminal, that closes on `esc`, on a click outside and on a second right click (KEY-024)
55. THE Diff_Viewer file menu SHALL list `Mark reviewed` or `Mark not reviewed` that toggles the Review_Mark of 21.38, `Copy path` that copies the path of the file relative to the project, and `Open file` that opens the file in the external editor of 5.8 when the file exists on this machine, and SHALL leave out `Open file` otherwise (KEY-024)
56. THE keybinding parser SHALL accept a binding that is a list of two or more chords written as `g g` or as a list, so that a Key_Sequence of any length up to 4 is a binding, and the default of the Diff_Viewer action `first` SHALL be the Key_Sequence `g g` and `home` (KEY-006)
57. WHEN the user presses a chord that starts a Key_Sequence in a context that binds one, THE TUI SHALL hold the chord as pending and not forward it, run the action when the sequence is complete, and when the next chord does not continue any sequence or 2 seconds pass, discard the pending chord and handle the new chord as a single chord, and the Which_Key_Panel SHALL list the pending Key_Sequence continuations (KEY-006)
58. IF a Key_Sequence is a prefix of another binding in the same context, or a binding in a context is shadowed by an exact single chord of the same context, THEN THE TUI SHALL report the conflict at startup as 12.5 does, and Key_Sequences SHALL apply only in the contexts that bind one, which by default are the Diff_Viewer, and never in the Composer while it holds text input focus (KEY-006)
59. THE sidebar SHALL draw a footer of the last two rows that stays in place while the sections scroll, with the project directory shortened with `~` for the home directory and cut from the left with `…` to the sidebar width, followed by `:<branch>` when the current directory is a worktree listed by `GET /api/worktree`, and below it the TUI version in `text-weak` as the Home_View footer of 3.13 shows it (SBP-005)
60. WHEN the user clicks the directory row of the footer, THE TUI SHALL open the Path_Menu of 22.61 for the directory, and WHILE the terminal height leaves fewer than 12 rows for the sidebar sections, THE footer SHALL shrink to the directory row (SBP-005)
61. WHEN the user opens the Path_Menu for a path, THE Dialog SHALL list `Copy path`, which copies the absolute path and shows a success toast `Path copied to clipboard`, and `Reveal folder`, which opens the folder in the file manager with `xdg-open` on Linux, `open` on macOS and `explorer` on Windows, with the path as the only argument and no shell (DLG-032)
62. THE Path_Menu SHALL list `Reveal folder` only while the TUI runs on a local terminal, which is when neither `SSH_CONNECTION` nor `SSH_TTY` is set, the folder exists and the platform opener is found, and IF the opener exits with an error, THEN THE TUI SHALL show the error in an error toast (DLG-032)
63. WHEN the user clicks the project name in the Session_View header or runs the action `Working directory`, THE TUI SHALL open a menu with `Copy path`, `Reveal folder` where 22.62 allows it, and `Move session` where the project has at least one worktree from `GET /api/worktree` (RTE-012)
64. WHEN the user selects `Move session`, THE TUI SHALL list the worktrees and the project folder, and after the user picks one, THE TUI SHALL show the Dialog of 22.65 and then call `PATCH /api/session/{id}/directory` with the directory, an empty value for the project folder, show a toast `Session moved to <directory>`, and IF the Core rejects it, THEN THE TUI SHALL show the Core message in an error toast and keep the session where it was (RTE-012)
65. WHEN the user picks a directory for `Move session` or `Draft_Move` while the session has changed files in `GET /api/session/{id}/diff` with the mode `git`, THE TUI SHALL show a Dialog `File changes found` that lists those files with their status letter and `+additions -deletions`, tells the user that the Core keeps the changes in the old directory and moves only the session, and offers `Move session` and `Cancel`, and WHEN the session has no changed file, THE TUI SHALL skip the Dialog (DLG-031)
66. WHEN the user runs the action `Move draft to new worktree`, THE TUI SHALL ask for the branch name with the Worktree_Name_Dialog of 21.77, show the Dialog of 22.65 when it applies, create the worktree with `POST /api/worktree` with the `session_id` of the active session so that the session switches to it, and keep the Composer text and attachments unchanged in the session (PRM-020)
67. WHILE the Draft_Move runs, THE Composer SHALL show the progress `Creating worktree…` and then `Moving session…`, and IF a step fails, THEN THE TUI SHALL show the Core message in an error toast titled `Creating workspace failed` and keep the draft and the session directory unchanged (PRM-020)
68. THE preferences SHALL include `tui.new_session_location` with the values `launch` and `inherit` (default `launch`) (LCH-017)
69. WHILE `tui.new_session_location` is `inherit`, THE TUI SHALL, after `POST /api/session` creates a session from a session whose `directory` is a worktree different from the project folder, call `PATCH /api/session/{id}/directory` with that directory, and IF the Core rejects the directory, THEN THE TUI SHALL keep the new session in the project folder and show the Core message in an info toast (LCH-017)
70. THE preferences SHALL include `tui.tabs_mode` with the values `auto`, `on` and `off` (default `auto`), where `auto` shows the Session_Tab strip while more than one session is open as 20.35 requires, `on` shows it while at least one session is open, and `off` never shows it, and the Settings page SHALL list it as `Session tabs` (RTE-014)
71. THE preferences SHALL include `tui.tabs_scope` with the values `all` and `directory` (default `all`), and WHILE it is `directory`, THE strip SHALL show only the tabs whose session `directory` equals the `directory` of the active session, and the number keys of 20.35 SHALL select among the shown tabs (RTE-014)
72. THE preferences SHALL include `tui.tabs_indicators` with the values `numbers` and `status` (default `numbers`), and WHILE it is `status`, THE strip SHALL replace each tab number by a glyph, the spinner frame for a busy session, `!` in the `error` token for an Unread_Mark of kind `error`, `•` in the `primary` token for an Unread_Mark of kind `activity` and `○` in `text-weak` otherwise, and the number keys SHALL still select the tabs (RTE-014)
73. WHEN the user accepts a file completion, or opens a file from the search Dialog, THE TUI SHALL record the absolute path with its use count and the time of use in `frecency.json` in the TUI data directory with the atomic write of 15.9, keep at most the 1000 most recently used entries, and fall back to memory with the notice of 15.9 when the file cannot be written (PRM-019)
74. WHEN the Composer lists file completions, or the search Dialog lists files, THE TUI SHALL order the paths returned by `GET /api/session/{id}/find` by the product of `1 / (position + 1)`, where position is the index in the Core result, and `1 + Frecency_Score`, keep the Core order for paths that were never used and for equal products, and never add a path the Core did not return (PRM-019)
75. WHEN the Composer lists completions for `@`, THE Composer SHALL add after the file rows at most 5 directory rows, each the path of a directory that holds at least one file of the Core result, ending with `/`, whose last segment contains the typed query as a subsequence, and WHEN the user accepts one, THE Composer SHALL insert `@<directory>/` as text, and the Composer SHALL offer no external reference completion (PRM-005)
76. WHEN every criterion of this requirement has a passing test, THE Parity_Matrix SHALL record each row listed in this requirement as built with the status `same`, with the requirement number `22.<n>` and the test names in its mapping, except the rows that the exclusions below keep `missing` or leave `partial` with an exact note, and THE parity report SHALL list no row of this requirement as `missing` that is not in the exclusions

#### Requirement 22 exclusions

These rows stay `missing` with the exclusion text given here, or are built only in part. Each reason names the Core operation that was checked.

- CMD-046 (background blocking tool calls): the Core has no operation that moves a running tool call to the background. `GET /api/session/{id}/background` (`session.background`, schema `DataListBackgroundChild`) only lists background child sessions, `POST /api/session/{id}/interrupt` aborts the whole turn, and `POST /api/shell/{id}/kill` ends a registered shell. The Core moves a shell to the background by itself when its timeout elapses or when the model sets `background`. The background-tool hint of TLN-016 is excluded for the same reason. The row stays `missing` and its `gap` becomes `out-of-scope`.
- DLG-030 (free-model picker): `ModelEntry` from `GET /api/model` holds `input_price` and `output_price` as required numbers and no free marker, so a price of 0 cannot be told from an unknown price and the TUI would mislabel models. The connect-provider half is covered by the Home_View notice that opens the provider Dialog (3.10, 3.11).
- DLG-033 (several accounts per integration): `PUT` and `DELETE /api/credential/{provider}` hold one credential per provider with no account identifier, label or active flag, and there is no list, rename or activate operation, so several accounts would need new Core operations.
- PRQ-006 (form route): the Core `QuestionRequest` items hold only `header`, `text`, `options` and `multiple`, and the reply is `answers: string[][]`, so typed fields (number, boolean, external address) and validation cannot be expressed. The question prompt of 8.6 already covers every field the Core can express.
- CMD-016 (release highlights): neither `bellu update check` (`selfupdate.Check`) nor `GET /api/info` (`HttpapiInfo` with `version`, `links` and `notices` that only report disabled links) returns release notes, and no `api/openapi.json` path returns a changelog. The update banner (13.13) and the Update Dialog (21.116) stay.
- RTE-010 (inline scrollback mode): Bubble Tea v2 chooses the alternate screen per frame, so a non-alternate view is possible, but the TUI renders one full-screen frame and the Timeline scroll, Find_Bar, selection, mouse regions, sidebar and Dialog overlays all assume it. The reference TUI uses a separate `mini` renderer with its own footer and scrollback writer, which would be a second interface. Requirement 14.1 keeps the alternate screen.
- Parts of built rows that are not built: PRM-005 builds directory rows derived from `GET /api/session/{id}/find` but no external-reference completion and no slash-argument directory completion, because the Core find operation takes only `query` and `limit` and returns files, so the row ends `partial`. DLG-031 and PRM-020 move the session but not the uncommitted changes, because the Core offers no operation that lists or moves the changes of a directory, so the row DLG-031 ends `partial`. TLN-024 uses the whole request time because the Core message holds no first-token time. TLR-019 links by tool name and target because the Core permission request holds no call identifier. TLN-008 draws one-row math and the diagram types in 22.35 and does not draw two-dimensional formula layouts.
- Rows kept excluded with their existing exclusion text: CMD-012, PRQ-010 and SBP-002 (no usage-limit data, decision 20.55), LCH-010 (decision 20.55), CMD-020, DLG-026, DLG-027 (pairing; the update half is the Update Dialog of 21.116), PRM-015, ARC-008, KEY-021, KEY-020, ARC-012, PRM-014, RTE-009, RTE-008 and ARC-003.
