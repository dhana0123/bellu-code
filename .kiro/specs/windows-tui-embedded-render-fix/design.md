# Windows TUI Embedded Render Fix Bugfix Design

## Overview

In embedded mode, `embeddedCore.Start` (`cmd/bellu/embedded_core.go`) only swaps the Go variable `os.Stderr`. The OS-level stderr handle, `log`'s default writer, `slog`'s default handler, and any writer that captured `os.Stderr` earlier still point at the console. Child processes started by the server also inherit the console. Their bytes land in the conhost screen buffer, and every later differential update from Bubble Tea is drawn in the wrong cells. The fix redirects stderr at the OS level, detaches child processes from the console on Windows, and forces one full repaint after tool calls and scans. Stdout is not touched because Bubble Tea draws there.

## Glossary

- **Bug_Condition (C)**: embedded mode, and a writer other than the TUI renderer reaches the TUI console.
- **Property (P)**: such bytes go to `tui-core.log`, a pipe, or the null device, and the layout stays correct.
- **Preservation**: `bellu serve`, `bellu tui --url`, child-process I/O read by the server, and Unix rendering are unchanged.
- **embeddedCore.Start**: starts `serveContext` in-process and returns the address and a stop func.
- **proc.Hide(cmd)**: new helper in `internal/proc` that detaches a child from the console.

## Bug Details

### Bug Condition

**Formal Specification:**
```
FUNCTION isBugCondition(X)
  INPUT: X = (mode, os, writer, target)
  OUTPUT: boolean
  RETURN X.mode = embedded
         AND X.writer != TUIRenderer
         AND X.target = TUIConsole
END FUNCTION
```

### Examples

- A `slog`/`log` writer created before Start writes a line to fd 2. Expected: the line appears in `tui-core.log`. Actual: it appears on the console and the sidebar border shifts.
- A shell tool call (`echo x; echo y 1>&2`) or a bellu-scan run inherits the console. Expected: the output is only in the tool result. Actual: conhost shows "▸ Thinking" inside the sidebar.
- A git or MCP child on Windows without `CREATE_NO_WINDOW` attaches to conhost and writes, or changes console modes.
- Edge case: a foreign write still happens. Expected: the next tool or scan completion repaints the full screen.

## Expected Behavior

### Preservation Requirements

**Unchanged Behaviors:**
- `bellu serve` prints "Bellu Code: <url>" and its logs to the terminal (3.1).
- `bellu tui --url` behaves as today (3.2). Start-line address discovery and start errors are unchanged (3.4).
- After stop, fd 2, `os.Stderr`, `log`, and `slog` are restored and the log file is closed (3.5).
- Exit codes, pipes read by the server, timeouts, and cancellation of children are unchanged (3.6).
- Existing Windows renderer patches stay as they are, and the existing winconsole scenarios still pass (3.9, 3.10).

**Scope:** All non-embedded modes and all output the server consumes through pipes are unaffected. Repaints happen only on tool or scan completion, never on a timer (3.8).

## Hypothesized Root Cause

1. **Variable-only redirect**: `os.Stderr = f` does not change the Win32 `STD_ERROR_HANDLE` or Unix fd 2. Anything that writes to the raw handle, plus cgo code and the Go runtime, still reaches the console.
2. **Writers captured early**: the `log` default logger, the `slog` default handler, and package-level loggers (for example `internal/logx`) hold the old `*os.File`.
3. **Console inheritance**: on Windows, children get the console unless created with `CREATE_NO_WINDOW`. Existing sites (`internal/core/shell/process_windows.go`, `internal/scanners/sandbox/proc_windows.go`) set only `CREATE_NEW_PROCESS_GROUP`. `internal/tschild/proc_windows.go` returns nil.
4. **No recovery**: the renderer never repaints, so one foreign write corrupts the screen for the rest of the session.

## Correctness Properties

Property 1: Bug Condition - Only the TUI renderer writes to the console in embedded mode

_For any_ write where isBugCondition holds (a logger created before or after Start, a direct print to fd 2, or child-process stdout/stderr), the fixed code SHALL send the bytes to `tui-core.log`, a pipe, or the null device. On Windows, every server child SHALL have `CREATE_NO_WINDOW` set. After a tool call or scan finishes, the TUI SHALL issue one full repaint.

**Validates: Requirements 2.1, 2.2, 2.3, 2.4, 2.5, 2.6**

Property 2: Preservation - Non-embedded modes and consumed child I/O unchanged

_For any_ input where isBugCondition does not hold, the fixed code SHALL behave as the original: serve and `--url` output, restored streams after stop, pipe contents, exit codes, and cancellation are identical, and no extra repaints happen without a tool or scan completion.

**Validates: Requirements 3.1, 3.2, 3.3, 3.4, 3.5, 3.6, 3.7, 3.8, 3.9, 3.10**

## Fix Implementation

**File**: `cmd/bellu/embedded_core.go`, function `embeddedCore.Start`
1. Replace the redirect with `redirectStderr(f) (restore func())`, implemented in two files:
   - `stderr_windows.go`: save `windows.GetStdHandle(STD_ERROR_HANDLE)`, call `windows.SetStdHandle(STD_ERROR_HANDLE, f.Fd())`, and set `os.Stderr = f`. Restore both on stop.
   - `stderr_unix.go`: `saved, _ := unix.Dup(2)`, `unix.Dup2(int(f.Fd()), 2)`, and set `os.Stderr = f`. Restore with `Dup2(saved, 2)` and close `saved`.
2. Save `log.Writer()` and `slog.Default()`, then call `log.SetOutput(f)` and `slog.SetDefault(slog.New(slog.NewTextHandler(f, nil)))`. If `internal/logx` caches a writer, add `logx.SetOutput(f)`. Restore all of these on stop, before `f.Close()`.
3. Do not change stdout. Order: redirect, then `serveContext`. The `exited` path and the `stop` path both call the same restore func.

**New package**: `internal/proc`
4. `proc.Hide(cmd *exec.Cmd)`. In `hide_windows.go` (`//go:build windows`): create `SysProcAttr` if nil and OR in `CreationFlags |= 0x08000000` (CREATE_NO_WINDOW), keeping existing flags. If `Stdin`, `Stdout`, or `Stderr` is nil or equals `os.Stdin`/`os.Stdout`/`os.Stderr`, set it to `nil`, which Go maps to the null device. In `hide_other.go` only the stream rule applies.
5. Call `proc.Hide` after `SysProcAttr` is set at these sites: `internal/core/tool/shell.go`, `internal/core/shell/registry.go`, `internal/scanners/belluscan/coordinator.go`, `internal/scanners/sandbox/{env,egress_host}.go`, `internal/core/mcp/manager.go`, `internal/core/plugin/manager.go`, `internal/core/format/{runner,builtins}.go`, `internal/core/snapshot/git.go`, `internal/core/worktree/worktree.go`, `internal/core/schedule/check.go`, `internal/retrieval/process.go`, `internal/tschild/tschild.go`, `internal/selfupdate/install.go`. Exclude `internal/core/httpapi/terminal.go` (PTY/ConPTY), `internal/tui/term/*` (editor, browser, clipboard are user-facing), and `cmd/bellu/open.go`/`tui_exit.go`.

**File**: `internal/tui/app/model.go`
6. On Windows in embedded mode only, when a tool-call part reaches a completed or error state, or a scan-finished event arrives, return `tea.ClearScreen` in the batch. Add a guard so each completion triggers at most one repaint. Pass the embedded flag to the model from the launcher.

## Testing Strategy

### Validation Approach

First reproduce on unfixed code (logger leak and inherited console), then verify the fix and preservation.

### Exploratory Bug Condition Checking

1. **Early logger leak**: create `log.New(os.Stderr, …)` and write after Start. On unfixed Unix code the line reaches the original fd 2 (captured via a pipe swapped in before the test), not the log file. This test will fail on unfixed code.
2. **Raw fd 2 write**: `syscall.Write(2, …)` after Start reaches the console. This test will fail on unfixed code.
3. **Windows flag**: the shell tool's command has no `CREATE_NO_WINDOW`. This test will fail on unfixed code.

### Fix Checking
```
FOR ALL w IN {early log.Logger, slog.Default, log.Print, raw fd2, child stderr} DO
  run Start; w.write(marker); stop
  ASSERT marker IN tui-core.log AND marker NOT IN capturedOriginalStderr
END FOR
```

### Preservation Checking
```
FOR ALL input WHERE NOT isBugCondition(input) DO
  ASSERT original(input) = fixed(input)
END FOR
```
Property-based testing with random markers, writer kinds, and Start/stop sequences (rapid) checks that after stop, fd 2 and `log`/`slog` write to the original stderr again.

### Unit Tests
- `cmd/bellu/embedded_core_stderr_test.go`: a logger created before Start writes to `tui-core.log`, and restore works (Unix fd test; Windows variant checks `GetStdHandle`).
- `internal/proc/hide_windows_test.go` (`//go:build windows`): `Hide` sets `0x08000000`, keeps `CREATE_NEW_PROCESS_GROUP`, and replaces `os.Stdout` with nil.
- `model_test.go`: tool completion in embedded Windows mode emits exactly one `ClearScreen`, and nothing is emitted otherwise.

### Property-Based Tests
- Random writer kinds and markers: never in the original stderr while running, always there after stop.
- Random `SysProcAttr` flag sets: `Hide` only adds `CREATE_NO_WINDOW`.
- Random message sequences: the number of `ClearScreen` commands equals the number of completions in embedded Windows mode, and zero otherwise.

### Integration Tests
- `.github/workflows/windows-console.yml` and `tools/winconsole`: add an embedded scenario with a fake provider turn that includes reasoning and a shell tool call writing to stdout and stderr. Assert that the sidebar border is in a single column, "Thinking" is right of the border, and no leaked text appears in the screen buffer. The existing scenarios must still pass.
- Manual: build `dist/bellu-test.exe`, copy it via scp, and have the user check it on their own Windows PC before any release.
