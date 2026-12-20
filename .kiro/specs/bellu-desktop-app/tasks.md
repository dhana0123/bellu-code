# Implementation Plan: Bellu Desktop App

## Overview

Builds the Electron shell in `desktop/` of `/home/ubuntu/bellu-code-next`. Order: scaffold, server lifecycle, access control, window and bridge, app integration, packaging, update, verification. Each phase builds and runs on its own. Property tests use `fast-check` and run at least 100 iterations. Tasks marked `*` are tests.

## Tasks

- [x] 1. Scaffold the desktop package
  - [x] 1.1 Create `desktop/` with `package.json`, `tsconfig.json`, `electron.vite.config.ts`, `README.md` and `.gitignore` entries for `desktop/out`, `desktop/build`, `desktop/dist`
    - Use pnpm, Node 22, `electron`, `electron-vite`, `electron-builder`, `electron-updater`, `electron-log`, `vitest`, `fast-check`, `@playwright/test`
    - Add scripts: `dev`, `build`, `pack`, `typecheck`, `test`, `e2e`
    - Do not add `desktop` to `web/pnpm-workspace.yaml`
    - _Requirements: 6.6, 6.7_
  - [x] 1.2 Add a minimal main process that opens a window on `BELLU_DESKTOP_SERVER_URL`
    - `dev` script: run `electron-vite dev` against a server started by hand with `go run ./cmd/bellu serve`
    - _Requirements: 1.1, 2.8_

- [x] 2. Server lifecycle
  - [x] 2.1 Implement `server/port.ts` (free loopback port) and `server/credentials.ts` (random password)
    - _Requirements: 2.1, 3.2_
  - [x] 2.2 Implement `server/supervisor.ts`: spawn, ready check on `/api/info`, restart policy, address-in-use retry, graceful shutdown
    - Resolve the binary path for packaged and development runs
    - Keep a 50-line stderr ring buffer
    - _Requirements: 2.1, 2.3, 2.4, 2.5, 2.7_
  - [x]* 2.3 Unit tests for the supervisor with fake processes and clock
    - Property: the supervisor reaches `failed` exactly when more than 3 unexpected exits fall within 60 s
    - Shutdown sends the graceful signal first and the kill after 5 s
    - _Requirements: 2.4, 2.5, 9.1_
  - [x] 2.4 Add the parent watcher to `cmd/bellu/serve.go`
    - When `BELLU_PARENT_PID` is set, poll that process every second and start graceful shutdown when it is gone
    - Add a Go test with a short-lived child that stands in for the parent
    - _Requirements: 2.6_
  - [x] 2.5 Splash and error windows (`resources/splash.html`, `resources/error.html`) with Retry and Open Logs
    - _Requirements: 2.2, 2.3_

- [x] 3. Local access control
  - [x] 3.1 Read `cmd/bellu/serveauth_test.go` and `internal/core/httpapi` to find how `BELLU_PASSWORD` is checked (Basic header, cookie, or other). Record the result in `design.md` under "Credentials"
    - _Requirements: 3.2, 3.4_
  - [x] 3.2 Attach the credential in `session.webRequest.onBeforeSendHeaders` for the Server_URL origin only (or perform the login request once if 3.1 requires a cookie)
    - Confirm that SSE requests from the page also carry it
    - _Requirements: 3.2, 3.3, 3.4_
  - [x]* 3.3 Test that a request without the credential gets a rejection from a real `bellu serve`, and that a request to any other origin never receives the credential
    - _Requirements: 3.2, 3.4_
  - [x] 3.4 Implement navigation, window-open and permission policy in `windows/main-window.ts` with `contextIsolation`, `sandbox`, `nodeIntegration: false`
    - _Requirements: 3.5, 3.6, 3.7_
  - [x]* 3.5 Property tests for the navigation policy over arbitrary URLs
    - _Requirements: 3.5, 9.1_

- [x] 4. Checkpoint: running `pnpm -C desktop dev` starts the bundled server, shows the splash, then the Bellu_App Home. Ask the user if questions arise.

- [x] 5. Window, bridge and menu
  - [x] 5.1 Implement `preload/index.ts`, `shared/bridge.ts` and `ipc.ts` with sender-origin and argument validation
    - _Requirements: 4.1, 4.2, 4.5_
  - [x]* 5.2 Unit tests for `openExternal` and `showItemInFolder` validation (including `file:`, `javascript:`, `smb:`, malformed and relative paths)
    - _Requirements: 4.2, 9.1_
  - [x] 5.3 Find where `web/packages/app/src` asks for a directory today. Add `desktop.ts` and call `openDirectory()` first when available, keeping the current behaviour as the browser fallback (Open Point 4)
    - Add the `[data-desktop-platform="darwin"]` header padding
    - Run `pnpm -C web typecheck && pnpm -C web test` to confirm the browser build is unchanged
    - _Requirements: 4.3, 4.4, 5.4_
  - [x] 5.4 Implement `menu.ts`. List the keyboard shortcuts the Bellu_App registers and drop any accelerator that collides
    - _Requirements: 5.3, 5.6_
  - [x] 5.5 Window state store, single instance lock, background colour by theme, context menu with spell check
    - _Requirements: 5.1, 5.2, 5.5, 5.8_
  - [x]* 5.6 Unit tests for window state restore (display present and missing)
    - _Requirements: 5.1, 9.1_
  - [x] 5.7 `bellu://open?path=` deep link on all three platforms, with the `desktop:open-project` handler in the Bellu_App
    - _Requirements: 5.7_

- [x] 6. Logging and diagnostics
  - [x] 6.1 Implement `logging.ts` with rotation and redaction, route server output through it, add Open Logs, add the uncaught exception dialog
    - _Requirements: 8.1, 8.2, 8.3, 8.4_
  - [x]* 6.2 Property test: for any line and password, redacted output contains neither the password nor an `Authorization` value
    - _Requirements: 8.2, 9.1_

- [x] 7. Packaging
  - [x] 7.1 Write `scripts/build.ts` for the ordered pipeline and `scripts/check-binary.ts` for the target check
    - Handle the per-target `bellu-scan` embed and fail with a clear message when absent
    - _Requirements: 6.1, 6.2_
  - [x]* 7.2 Unit tests for `check-binary` with wrong OS, wrong architecture and missing file fixtures
    - _Requirements: 6.2, 9.1_
  - [x] 7.3 Write `electron-builder.config.ts`: app id, product name, brand icons from `brand-bellu-code`, `extraResources`, targets per OS, signing when env is present and a printed list of skipped steps when not
    - _Requirements: 6.3, 6.4, 6.5_
  - [x] 7.4 Build and run an unpacked Linux package here. Confirm the app starts, the window shows Home, and quitting leaves no `bellu` process
    - _Requirements: 2.5, 2.6, 6.2_
  - [x] 7.5 Update `docs/build.md` and `desktop/README.md` with the commands, environment variables and the signing notes
    - Confirm `go build ./cmd/bellu` and `pnpm -C web build` still give the same result
    - _Requirements: 6.6, 6.7_

- [x] 8. Auto update
  - [x] 8.1 Implement `updater.ts` with the 6-hour check, status events to the page, install on quit or on `installUpdate()`, and the disable switches
    - Leave the feed URL as configuration (Open Point 2)
    - _Requirements: 7.1, 7.2, 7.3, 7.4, 7.5_
  - [x]* 8.2 Unit tests with a fake updater: disabled in development, disabled by `BELLU_DESKTOP_NO_UPDATE=1`, status forwarded
    - _Requirements: 7.5, 9.1_

- [x] 9. End-to-end and CI
  - [x] 9.1 Playwright Electron test against a fake-provider server: Home shows, a message can be sent, quit leaves no process
    - _Requirements: 9.2_
  - [x] 9.2 Screenshot comparison of Home between the Main_Window and the browser at the same viewport, at most 0.1 percent pixel difference
    - _Requirements: 1.5, 9.3_
  - [x] 9.3 Add the CI jobs: unit tests on Linux, macOS and Windows; e2e on Linux under `xvfb`; release job that builds each target and uploads the packages
    - _Requirements: 9.4, 6.3_

- [x] 10. Final checkpoint: all unit and e2e tests pass, the unpacked Linux package runs, and the Bellu_App source diff contains only the changes of task 5.3 and 5.7. Ask the user if questions arise.
