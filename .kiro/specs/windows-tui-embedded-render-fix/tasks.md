# Implementation Plan

- [x] 1. Write bug condition exploration test
  - **Property 1: Bug Condition** - Only the TUI renderer writes to the console in embedded mode
  - **CRITICAL**: This test MUST FAIL on unfixed code. Do not fix the test or the code when it fails.
  - `cmd/bellu/embedded_core_stderr_test.go` (Unix): swap fd 2 for a pipe before the test, create `log.New(os.Stderr, …)` before Start, then after Start write random markers (rapid) via that early logger and via `syscall.Write(2, …)`; stop
  - isBugCondition: mode = embedded AND writer != TUIRenderer AND target = TUIConsole
  - Assert: marker IN `tui-core.log` AND marker NOT IN captured original stderr
  - Run on UNFIXED code, expect FAILURE, and record the counterexamples
  - _Requirements: 1.1, 1.2, 2.1, 2.2_

- [x] 2. Write preservation property tests (BEFORE the fix)
  - **Property 2: Preservation** - Non-embedded modes and consumed child I/O unchanged
  - Observe on unfixed code: after stop, `os.Stderr`, `log`, and `slog` write to the original stderr again, the log file is closed, and the start-line address and start errors are reported
  - rapid test over random markers, writer kinds, and Start/stop sequences: after stop, output reaches the original stderr
  - Run on UNFIXED code, expect PASS
  - _Requirements: 3.3, 3.4, 3.5_

- [x] 3. Redirect stderr at the OS level in embedded mode
  - Add `redirectStderr(f) (restore func())` in `cmd/bellu/stderr_windows.go` (`Get/SetStdHandle(STD_ERROR_HANDLE)`) and `cmd/bellu/stderr_unix.go` (`Dup`/`Dup2` fd 2), both also setting `os.Stderr`
  - In `embeddedCore.Start`: save and redirect `log.SetOutput(f)` and `slog.SetDefault(...)` (plus `logx` if it caches a writer), redirect before `serveContext`, and use one restore func on both the `exited` and `stop` paths, before `f.Close()`. Stdout is not touched.
  - _Bug_Condition: isBugCondition with writer in {early logger, log, slog, raw fd 2}_
  - _Expected_Behavior: bytes go to tui-core.log, never to the console_
  - _Preservation: 3.1, 3.3, 3.4, 3.5_
  - _Requirements: 2.1, 2.2, 3.1, 3.3, 3.4, 3.5_

- [x] 4. Add the `internal/proc.Hide` helper
  - `hide_windows.go`: create `SysProcAttr` if nil and OR in `CREATE_NO_WINDOW` (0x08000000), keeping existing flags. Apply the stream rule: nil, `os.Stdin`, `os.Stdout`, or `os.Stderr` become nil (null device).
  - `hide_other.go`: stream rule only
  - Tests: `hide_windows_test.go` checks the flag and `CREATE_NEW_PROCESS_GROUP` are kept; a rapid property checks that random flag sets only gain `CREATE_NO_WINDOW`, and that pipes and buffers stay untouched
  - _Requirements: 2.3, 2.4, 3.6_

- [x] 5. Apply `proc.Hide` at the child-process call sites
  - Call after `SysProcAttr` is set in: `internal/core/tool/shell.go`, `internal/core/shell/registry.go`, `internal/scanners/belluscan/coordinator.go`, `internal/scanners/sandbox/{env,egress_host}.go`, `internal/core/mcp/manager.go`, `internal/core/plugin/manager.go`, `internal/core/format/{runner,builtins}.go`, `internal/core/snapshot/git.go`, `internal/core/worktree/worktree.go`, `internal/core/schedule/check.go`, `internal/retrieval/process.go`, `internal/tschild/tschild.go`, `internal/selfupdate/install.go`
  - Exclude `internal/core/httpapi/terminal.go`, `internal/tui/term/*`, `cmd/bellu/open.go`, and `cmd/bellu/tui_exit.go`
  - _Bug_Condition: isBugCondition with writer = child stdout/stderr_
  - _Preservation: exit codes, pipes read by the server, timeouts, and cancellation unchanged (3.6)_
  - _Requirements: 2.3, 2.4, 3.6_

- [x] 6. Add one full repaint after tool or scan completion (embedded Windows only)
  - `internal/tui/app/model.go`: pass the embedded flag from the launcher, and return `tea.ClearScreen` once when a tool part reaches completed/error or a scan-finished event arrives, with a guard against repeats
  - `model_test.go`: a rapid property checks that the `ClearScreen` count equals the completion count in embedded Windows mode and is zero otherwise
  - _Requirements: 2.5, 3.8, 3.9_

- [x] 7. Extend the Windows console integration test
  - Add an embedded scenario to `tools/winconsole` and `.github/workflows/windows-console.yml`: a fake provider turn with reasoning and a shell tool call that writes to stdout and stderr
  - Assert the sidebar border is in a single column, "Thinking" is right of the border, and no leaked text is in the screen buffer. The existing scenarios must still pass.
  - _Requirements: 2.6, 3.10_

- [x] 8. Checkpoint: build, vet, and test
  - **Property 1: Expected Behavior**: re-run the task 1 test, which must PASS now
  - **Property 2: Preservation**: re-run the task 2 tests, which must still PASS
  - Run `go build ./... && go vet ./...` for `GOOS=linux` and `GOOS=windows`, then run the tests for `cmd/bellu`, `internal/proc`, `internal/tui/app`, and the changed call-site packages
  - Ask the user if questions arise
  - _Requirements: 2.1–2.6, 3.1–3.10_

- [x] 9. Build `dist/bellu-test.exe` for manual testing
  - `GOOS=windows GOARCH=amd64 go build -o dist/bellu-test.exe ./cmd/bellu`
  - Give the user the scp command to copy it to their Windows PC, and wait for their check before any release
  - _Requirements: 2.6, 3.2_
