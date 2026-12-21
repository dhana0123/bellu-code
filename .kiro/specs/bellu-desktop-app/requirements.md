# Requirements Document

## Introduction

Bellu Code Next (`/home/ubuntu/bellu-code-next`) is a single Go server (`bellu serve`) plus a SolidJS web app (`web/packages/app`). The web app is embedded into the Go binary with the `embedweb` build tag and served by the server on one port. Today it is used in a browser.

This feature adds an Electron desktop app for Bellu Code Next. The desktop app is a thin shell: it starts and supervises the `bellu` binary, opens a native window on the app the server serves, and adds the desktop features a browser lacks (native menu, window state, folder picker, external links, single instance, packaging, auto update). The UI, layout and behaviour stay the same as the web app because the window renders the same web app served by the same server. No UI code is copied or rewritten.

The existing Electron desktop app in the previous codebase is a behavioural reference only. No source is copied from it, because it is tied to the CLI of that codebase and its services.

## Glossary

- **Desktop_App**: The Electron application added by this feature, in `desktop/` at the root of the New_Project.
- **Main_Process**: The Electron main process of the Desktop_App.
- **Bellu_Binary**: The Go `bellu` executable built from `cmd/bellu` with `-tags embedweb`, so the web app is embedded.
- **Bellu_Server**: The `bellu serve` process that the Desktop_App starts from the Bellu_Binary.
- **Bellu_App**: The web app in `web/packages/app`, served by the Bellu_Server.
- **Main_Window**: A BrowserWindow that shows the Bellu_App.
- **Server_URL**: `http://127.0.0.1:<port>`, the address of the Bellu_Server started by the Desktop_App.
- **Preload_Bridge**: The preload script that exposes a small, typed API to the page through `contextBridge`.
- **Release_Targets**: macOS (arm64, x64), Windows (x64, arm64) and Linux (x64, arm64).

## Requirements

### Requirement 1: Same UI as the web app

**User Story:** As a user, I want the desktop app to look and behave like the web app, so that I do not have to learn a second interface.

#### Acceptance Criteria

1. THE Main_Window SHALL load the Bellu_App from the Server_URL and SHALL NOT load any other copy of the UI.
2. THE Desktop_App SHALL NOT contain a fork, copy or reimplementation of any file under `web/packages/app`, `web/packages/ui` or `web/packages/client`.
3. WHEN the Bellu_App changes and the Bellu_Binary is rebuilt, THE Desktop_App SHALL show the changed UI without a code change in `desktop/`.
4. THE Desktop_App SHALL NOT inject CSS or scripts into the page, with the exception of the title bar inset rules in Requirement 5.
5. FOR ALL routes defined in `web/packages/app/src/routes.tsx`, THE Main_Window SHALL render the same screen as the browser does at the same path.

### Requirement 2: Bundled Bellu_Server lifecycle

**User Story:** As a user, I want the app to start everything it needs, so that I only open one application.

#### Acceptance Criteria

1. WHEN the Desktop_App starts, THE Main_Process SHALL choose a free loopback port, start `bellu serve --hostname 127.0.0.1 --port <port>` from the bundled Bellu_Binary, and wait until `GET /api/info` on the Server_URL succeeds before it shows the Main_Window.
2. WHILE the Bellu_Server starts, THE Desktop_App SHALL show a native splash window with the Bellu brand mark, and SHALL close it when the Main_Window is shown.
3. IF the Bellu_Server does not answer `GET /api/info` within 30 seconds, THEN THE Desktop_App SHALL show an error window with the last 50 lines of the server's stderr, a Retry button and an Open Logs button.
4. IF the Bellu_Server exits while the Desktop_App is running, THEN THE Main_Process SHALL restart it up to 3 times within 60 seconds with a short backoff, and SHALL then show the error window of criterion 3.
5. WHEN the last window is closed on Windows or Linux, or the user chooses Quit on any platform, THE Main_Process SHALL stop the Bellu_Server with a graceful signal and SHALL kill it after 5 seconds if it has not exited.
6. THE Main_Process SHALL NOT leave an orphaned Bellu_Server process after a normal quit, a crash of the Main_Process, or a forced quit. The Bellu_Server SHALL shut itself down within 5 seconds after the Main_Process no longer exists, on every Release_Target.
7. THE Main_Process SHALL start the Bellu_Server with the working directory set to the user's home directory, so the server resolves config and data in `~/.config/bellucode` and `~/.local/share/bellu` exactly as the CLI does.
8. WHERE the environment variable `BELLU_DESKTOP_SERVER_URL` is set, THE Desktop_App SHALL use that URL and SHALL NOT start a Bellu_Server. This supports development against a server run by hand.

### Requirement 3: Local access control

**User Story:** As a user, I want other programs on my machine and network to be unable to use my session, so that my keys and code stay private.

#### Acceptance Criteria

1. THE Main_Process SHALL bind the Bellu_Server to `127.0.0.1` only.
2. THE Main_Process SHALL generate a random password of at least 32 bytes for each launch, pass it to the Bellu_Server through the `BELLU_PASSWORD` environment variable (never on the command line), and SHALL attach the matching credential to every request the Main_Window makes to the Server_URL.
3. THE Desktop_App SHALL NOT write the password to disk, to logs, or to the Preload_Bridge.
4. A request to the Server_URL without the credential SHALL be rejected by the Bellu_Server.
5. THE Main_Window SHALL only navigate inside the Server_URL origin. WHEN the page tries to open any other URL, THE Main_Process SHALL deny the navigation and open `http`/`https` URLs in the system browser, and SHALL ignore every other scheme.
6. THE Main_Window SHALL run with `contextIsolation: true`, `nodeIntegration: false`, `sandbox: true` and `webSecurity: true`.
7. THE Main_Process SHALL deny every permission request except clipboard write, and every window creation request that is not an external link.

### Requirement 4: Preload bridge and native features

**User Story:** As a user, I want native pickers and system integration, so that the app feels like a desktop app.

#### Acceptance Criteria

1. THE Preload_Bridge SHALL expose `window.belluDesktop` with: `platform`, `version`, `openDirectory()`, `openExternal(url)`, `showItemInFolder(path)`, `onUpdateStatus(cb)` and `installUpdate()`.
2. THE Preload_Bridge SHALL validate the arguments of each call in the Main_Process, and SHALL accept `openExternal` only for `http` and `https` URLs.
3. THE Bellu_App SHALL keep working when `window.belluDesktop` is undefined (in a browser). The Bellu_App SHALL feature-detect it and fall back to its existing browser behaviour.
4. WHERE the Bellu_App has a folder or project chooser, THE Bellu_App SHALL call `window.belluDesktop.openDirectory()` when it exists, and the Main_Process SHALL show the native folder dialog.
5. THE Desktop_App SHALL NOT expose Node.js, `ipcRenderer` or Electron objects to the page.

### Requirement 5: Window and menu behaviour

**User Story:** As a user, I want the window to behave like other apps on my system.

#### Acceptance Criteria

1. THE Desktop_App SHALL restore the size, position, maximized state and display of the Main_Window from the previous run, and SHALL fall back to the default size 1280×800 when the stored display no longer exists.
2. THE Desktop_App SHALL allow only one running instance. WHEN a second instance starts, THE Desktop_App SHALL focus the existing Main_Window.
3. THE Desktop_App SHALL provide a native application menu with the standard roles: App (macOS), File (New Window, Close), Edit, View (Reload, Zoom In/Out/Reset, Toggle Full Screen, Toggle Developer Tools in development builds only), Window and Help (Documentation, Open Logs).
4. THE Desktop_App SHALL use the standard OS title bar on Windows and Linux. On macOS it SHALL use `hiddenInset` traffic lights, and the Bellu_App SHALL keep its header clear of them by reading the `data-desktop-platform="darwin"` attribute that the Preload_Bridge sets on `<html>`.
5. THE Desktop_App SHALL follow the system light and dark setting for the window background, and SHALL set the window background colour to the Bellu_App's background colour before first paint to avoid a white flash.
6. THE Desktop_App SHALL support the keyboard shortcuts already defined by the Bellu_App, and the menu SHALL NOT claim any accelerator that the Bellu_App handles itself.
7. THE Desktop_App SHALL register the `bellu://` protocol. WHEN a `bellu://open?path=<dir>` link is opened, THE Desktop_App SHALL focus the Main_Window and open that directory as a project in the Bellu_App.
8. THE Desktop_App SHALL provide a context menu for editable fields and selected text (cut, copy, paste, select all, spell check suggestions).

### Requirement 6: Packaging and release

**User Story:** As a maintainer, I want one command to produce installers, so that I can ship the desktop app.

#### Acceptance Criteria

1. THE build SHALL run in this order: build the web app, copy it to `internal/webui/dist`, build the Bellu_Binary with `-tags embedweb` for the target, build the Electron main and preload code, then package with electron-builder.
2. THE package SHALL contain the Bellu_Binary outside `app.asar`, in the application's resources directory, and the build SHALL fail if the binary is missing or built for another target.
3. THE package SHALL produce: `.dmg` and `.zip` for macOS, NSIS installer for Windows, and AppImage and `.deb` for Linux, for each Release_Target the build host can produce.
4. THE app identifier SHALL be `ai.bellucode.desktop` and the product name SHALL be `Bellu Code`. THE package SHALL use the Bellu brand icons from `brand-bellu-code` and no names, URLs or icons from the upstream project the old app was derived from.
5. THE macOS build SHALL be signed and notarized, and THE Windows build SHALL be signed, WHEN the signing environment variables are present. WHEN they are absent, THE build SHALL still produce unsigned packages and SHALL print which steps were skipped.
6. THE build SHALL be reproducible from a fresh clone with the commands documented in `desktop/README.md` and `docs/build.md`.
7. THE `desktop/` package SHALL NOT make the existing `go build ./cmd/bellu` or `pnpm -C web build` commands fail or change their output.

### Requirement 7: Auto update

**User Story:** As a user, I want to get new versions without reinstalling by hand.

#### Acceptance Criteria

1. WHERE the app is packaged and the update feed is configured, THE Desktop_App SHALL check for an update at start and every 6 hours, and SHALL download it in the background.
2. WHEN an update is downloaded, THE Desktop_App SHALL tell the Bellu_App through `onUpdateStatus` and SHALL install it on the next quit, or immediately when the user calls `installUpdate()`.
3. THE Desktop_App SHALL verify the update signature through electron-updater and SHALL reject an update that fails verification.
4. THE Desktop_App SHALL NOT use `bellu update` (the CLI self-updater) to replace the Bellu_Binary inside the package.
5. THE Desktop_App SHALL NOT check for updates in development builds, and SHALL provide a setting-free way to turn updates off through the environment variable `BELLU_DESKTOP_NO_UPDATE=1`.

### Requirement 8: Logging and diagnostics

**User Story:** As a user and as a maintainer, I want to find out why the app did not start.

#### Acceptance Criteria

1. THE Desktop_App SHALL write Main_Process logs and Bellu_Server stdout and stderr to the OS log directory, with rotation at 5 MB and at most 5 files.
2. THE logs SHALL NOT contain the generated password, provider API keys, or `Authorization` header values.
3. THE Help menu SHALL provide Open Logs, which opens the log directory in the system file manager.
4. IF the Main_Process hits an uncaught exception, THEN THE Desktop_App SHALL log it and show a dialog with Restart and Quit.

### Requirement 9: Verification

**User Story:** As a maintainer, I want automated checks, so that regressions in the shell are caught.

#### Acceptance Criteria

1. THE `desktop/` package SHALL have unit tests for: free port selection, server supervision and restart limits, password generation and redaction, navigation and permission policy, `openExternal` validation, window state restore and the build-order guard of Requirement 6.2.
2. THE `desktop/` package SHALL have an end-to-end test with Playwright's Electron support that launches the Desktop_App against a fake-provider Bellu_Server (`BELLU_PARITY_PROVIDER=fake`), and checks that the Main_Window shows Home, a message can be sent in a new session, and quitting leaves no `bellu` process.
3. THE end-to-end test SHALL compare a screenshot of Home from the Main_Window with a screenshot of the same route from the browser at the same viewport, with a pixel difference of at most 0.1 percent.
4. THE CI workflow SHALL run the unit tests on Linux, macOS and Windows, and the end-to-end test on Linux under `xvfb`.

## Out of Scope

- Any change to the layout, styling or behaviour of the Bellu_App, beyond the feature detection in Requirement 4.3 and the macOS inset in Requirement 5.4.
- Mobile apps and a hosted (remote) mode where the window connects to a server on another machine.
- A built-in terminal or a node-pty based PTY. The Bellu_Server owns that.
- Replacing the CLI `bellu` binary installed by `install.sh`.
- Linux `.rpm`, Snap and Flatpak packages.

## Open Points

1. **Auth scheme.** The server accepts `BELLU_PASSWORD` but this spec does not fix whether the credential is an HTTP Basic header or a cookie. Task 3.1 reads `cmd/bellu/serveauth_test.go` and `internal/core/httpapi` and records the answer in `design.md` before task 3.2.
2. **Update feed.** The place that hosts update files (GitHub Releases or an S3 bucket) is not decided. The feed URL is configuration in `electron-builder.config.ts`; Requirement 7 stays disabled until it is set.
3. **Signing identities.** Apple Developer ID and a Windows certificate are needed for Requirement 6.5. Without them, unsigned builds are produced.
4. **Folder chooser in the Bellu_App.** Task 5.2 finds where the app asks for a directory today. If the server already provides a directory browser, the native picker is an addition and the existing one stays as the browser fallback.
