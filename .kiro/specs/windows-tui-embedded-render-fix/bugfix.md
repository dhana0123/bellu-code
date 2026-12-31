# Bugfix Requirements Document

## Introduction

On Windows 10/11 in the classic cmd.exe console (conhost), running `bellu` or `bellu tui` without `--url` corrupts the terminal UI, usually right after the first reply. The sidebar loses its right border, the border and sidebar rows drift toward column 0, a collapsed "▸ Thinking: …" row is drawn inside the sidebar instead of the timeline column, reply text is split across columns ("…coding assis      tant…"), and black rectangles cover the gray user-message block and the composer. The corruption persists for the rest of the session.

The bug only appears when the TUI starts the server in the same process (embedded mode). The same console, font and window size render correctly when the TUI runs against a separate server (`bellu tui --url …`, including over `ssh -t` from the same cmd window). Patching the renderer (cursor movement, window size, last column, TERM, color depth) did not fix it. A headless Windows console test with a fake provider and no child-process activity did not reproduce it.

The working hypothesis is that in embedded mode something other than the TUI renderer writes to the console the TUI draws on. Candidates are server loggers that captured the real stderr/stdout handle before the embedded server redirected it, direct prints in the server path, and child processes (bellu-scan, git, MCP servers, LSP servers, formatters, the shell tool, update checks) that inherit the interactive console. conhost places those bytes straight into the screen buffer. The renderer's model of the screen then no longer matches the real screen, and every later differential update lands in the wrong cells.

Scope: in embedded-server mode, only the TUI renderer may write to the console the TUI draws on. All server log output and all child-process stdout/stderr must go to the log file or to a pipe. Child processes must not inherit the interactive console. If a foreign write still happens, the TUI must recover with a full repaint.

Glossary used below:
- **Embedded mode**: the TUI was started without `--url` and runs the server inside the same process.
- **TUI console**: the console or terminal that the TUI renderer draws on.
- **Foreign write**: any byte that reaches the TUI console from a source other than the TUI renderer, whether from this process or a child process.
- **Server log output**: any diagnostic, log or status text produced by the server, its subsystems, or the libraries it uses.
- **Core log file**: `tui-core.log` in the Bellu data directory.

## Bug Analysis

### Current Behavior (Defect)

1.1 WHEN the TUI runs in embedded mode on Windows conhost and the server, a subsystem or a library emits server log output through a writer bound to the original stderr or stdout handle before the embedded server redirected stderr THEN the system writes that text onto the TUI console

1.2 WHEN the TUI runs in embedded mode and the server path prints directly to the process's standard output or standard error (formatted prints, built-in print functions, the default logger) THEN the system writes that text onto the TUI console

1.3 WHEN the TUI runs in embedded mode and the server starts a child process (bellu-scan, git, an MCP server, an LSP server, a formatter, the shell tool, an update check, or any other external command) whose stdout or stderr is inherited or bound to the process's console handles THEN the system lets the child's output reach the TUI console

1.4 WHEN the TUI runs in embedded mode on Windows and the server starts a child process without detaching it from the interactive console THEN the child process inherits the TUI console and can write to it, change its modes, or read keyboard input from it

1.5 WHEN a foreign write reaches the TUI console on Windows conhost THEN the system keeps drawing differential updates against a screen model that no longer matches the real screen buffer. The result is permanent layout corruption: the sidebar right border is missing or shifted, sidebar rows drift left, the "▸ Thinking: …" row starts at column 0 inside the sidebar, reply text is split across columns, and black rectangles cover the user-message block and the composer.

1.6 WHEN the layout has been corrupted by a foreign write THEN the system does not recover on its own, and the corruption stays until the user forces a resize or restarts

### Expected Behavior (Correct)

2.1 WHEN the TUI runs in embedded mode and any server log output is produced, including by writers created before the embedded server started THEN the system SHALL write it to the core log file or discard it, and SHALL NOT write it to the TUI console

2.2 WHEN the TUI runs in embedded mode and the server path writes to the process's standard output or standard error THEN the system SHALL send those bytes to the core log file or discard them, and SHALL NOT write them to the TUI console

2.3 WHEN the TUI runs in embedded mode and the server starts any child process THEN the system SHALL connect the child's stdout and stderr to a pipe, the core log file, or a null device. The child's output SHALL NOT reach the TUI console. Output the server already consumes (for example scan results read from a pipe) SHALL still reach the server.

2.4 WHEN the TUI runs in embedded mode on Windows and the server starts any child process THEN the system SHALL start it without the interactive console attached, with no inherited console input or output handles, and without opening a new visible console window

2.5 WHEN a foreign write still reaches the TUI console despite 2.1–2.4 THEN the system SHALL detect it or guard against it, and SHALL do a full repaint of the TUI within a bounded time, so the layout returns to correct: the sidebar right border in a single column, the "▸ Thinking: …" row to the right of the border, no split words, and no black rectangles

2.6 WHEN the TUI runs in embedded mode on Windows conhost and a reply is produced while the server runs child-process work (for example a bellu-scan scan or a shell tool call) THEN the system SHALL render the same layout as `bellu tui --url` against a separate server in the same console, font and window size

### Unchanged Behavior (Regression Prevention)

3.1 WHEN the user runs `bellu serve` THEN the system SHALL CONTINUE TO print the start line ("Bellu Code: <url>") and server logs to the terminal as it does today

3.2 WHEN the user runs `bellu tui --url <url>` against a separate server THEN the system SHALL CONTINUE TO behave and render exactly as it does today, including over `ssh -t` from Windows cmd

3.3 WHEN the TUI runs in embedded mode THEN the system SHALL CONTINUE TO append the server logs to the core log file, including log lines that today leak to the console

3.4 WHEN the TUI runs in embedded mode THEN the system SHALL CONTINUE TO find the embedded server's listen address from its start line and connect to it, and SHALL CONTINUE TO report a start error when the embedded server fails to start

3.5 WHEN the embedded server stops at TUI exit THEN the system SHALL CONTINUE TO restore the process's original standard streams and close the core log file, and any output after the TUI exits SHALL CONTINUE TO appear on the terminal

3.6 WHEN child processes run in any mode THEN the system SHALL CONTINUE TO deliver their exit codes, the stdout and stderr that the server reads (scan reports, git output, MCP and LSP protocol streams, shell tool output shown to the agent), timeouts and cancellation exactly as today

3.7 WHEN the TUI runs on Linux or macOS in embedded mode THEN the system SHALL CONTINUE TO render as it does today. The same log and child-process isolation from 2.1–2.3 MAY apply there, but it SHALL NOT change visible output or functional behavior.

3.8 WHEN no foreign write happens THEN the system SHALL CONTINUE TO use differential rendering with no extra full repaints that cause visible flicker or measurable rendering overhead

3.9 WHEN the user resizes the window, uses the keyboard, mouse or paste in the composer, or the TUI exits and restores the console THEN the system SHALL CONTINUE TO behave as it does today, including the existing Windows renderer patches (no hard-tab or backspace cursor moves, visible window size, empty last column, TERM and color settings)

3.10 WHEN the Windows console test (tools/winconsole, windows-console workflow) runs its existing scripted fake-provider scenarios THEN the system SHALL CONTINUE TO pass them

## Bug Condition

```pascal
FUNCTION isBugCondition(X)
  INPUT: X = (mode, os, writer, target)
         mode   ∈ {embedded, remote(--url), serve}
         writer = the source of a byte stream (TUI renderer, server logger,
                  direct print, child process)
         target = the handle or device the bytes reach
  OUTPUT: boolean

  RETURN X.mode = embedded
     AND X.writer ≠ TUI renderer
     AND X.target = TUI console
END FUNCTION
```

The visible corruption (1.5) shows up when isBugCondition holds and the OS is Windows conhost. The leak itself (1.1–1.4) is a defect on every OS.

```pascal
// Property: Fix Checking
FOR ALL X WHERE isBugCondition(X) DO
  result ← run'(X)
  ASSERT bytes_on_TUI_console(result, X.writer) = ∅
     AND (X.writer is server log output ⇒ appears_in(core log file) OR discarded)
     AND (X.writer is child process     ⇒ stdout/stderr went to pipe/log/null
                                          AND child has no inherited console)
     AND layout(result) = layout(remote_mode, same console, same size)
END FOR

// Property: Recovery
FOR ALL foreign writes W that still reach the TUI console DO
  ASSERT full_repaint occurs within bounded time
     AND layout after repaint = expected layout
END FOR

// Property: Preservation Checking
FOR ALL X WHERE NOT isBugCondition(X) DO
  ASSERT F(X) = F'(X)   // serve output, --url mode, child-process results,
                        // core log contents, non-Windows rendering
END FOR
```

## Acceptance Test Idea

Extend the Windows console test (tools/winconsole and the windows-console workflow on windows-2022 and windows-2025 runners) with an embedded-mode scenario that does child-process work:

1. Start `bellu` with no `--url` in a real conhost console, with the scripted fake provider (BELLU_PARITY_PROVIDER=fake) and a non-trivial project directory (a git repo with files).
2. Script a turn that produces reasoning (a collapsed "▸ Thinking: …" row) and a reply, plus at least one real child-process action, for example a bellu-scan scan of the project and a shell tool call that writes to both stdout and stderr. Make the server emit a known log marker such as `BELLU-LEAK-PROBE` through each log path (the standard logger, a logger created at package init, the server's own logger) and through a child process writing to stderr.
3. After the reply, read the console screen buffer and assert:
   - The sidebar right border character is in the same single column on every sidebar row.
   - The "▸ Thinking: …" row starts to the right of that border column.
   - The reply text has no split words (the expected reply string is found contiguous on screen).
   - The user-message block and composer cells have the expected background attributes, with no black rectangles.
   - No log marker, no "[bellud]" prefix, and no child-process output appear anywhere in the screen buffer.
4. Assert that `tui-core.log` contains the server log markers.
5. Recovery check: from a helper process attached to the same console, write a stray string to the console, then assert that within a bounded time the screen buffer again matches the layout assertions in step 3.
6. Regression checks: run the existing fake-provider scenarios unchanged, and run `bellu serve` in a console and assert that its start line and logs still appear in the terminal.
