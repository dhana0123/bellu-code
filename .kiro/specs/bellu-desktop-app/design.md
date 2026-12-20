# Design Document

## Overview

The Desktop_App is an Electron shell in `desktop/`. It does three things: run the Bellu_Binary, open a window on it, and add native features. The UI is the Bellu_App served by the Bellu_Server, so layout and behaviour match the browser by construction (Requirement 1).

```mermaid
flowchart LR
  subgraph Electron
    M[Main_Process]
    W[Main_Window<br/>sandboxed renderer]
    P[Preload_Bridge]
  end
  S[bellu serve<br/>127.0.0.1:port<br/>embedded Bellu_App]
  M -- spawn, supervise, BELLU_PASSWORD --> S
  W -- HTTP + SSE with credential --> S
  W --- P
  P -- IPC, validated --> M
  M -- dialogs, menu, updater --> OS[(OS)]
```

### Decisions

| Decision | Chosen | Alternative | Why |
| --- | --- | --- | --- |
| How the window gets the UI | Load `http://127.0.0.1:<port>` served by the Go server | Load `web/packages/app/dist` from disk with a custom protocol | The app is built for same-origin use with the API and the event stream. The Go server already serves it with the right headers and the route fallback. No second copy to keep in sync. |
| Server process | Child process of the Main_Process | Run as an OS service shared with the CLI | A child gives a clear lifecycle and no leftover process. A shared service is more moving parts and a port other programs can find. |
| Port | Main_Process picks a free port and passes `--port` | `--port 0` and read the port from output | `serve` accepts `--port` but the printed port format is not a stable contract. Picking first is deterministic. A short window where another program takes the port is handled by the retry in task 2.2. |
| Package location | `desktop/` at repo root, own `package.json`, not part of `web/` workspace | `web/packages/desktop` | The web workspace builds with pnpm and Vite for browsers. Electron needs its own build and native tooling, and Requirement 6.7 says the web build must not change. |
| Build tool | `electron-vite` + `electron-builder` | Hand-written esbuild and electron-forge | Both are used by the reference desktop app and are well supported. Only main and preload are compiled. |
| Auth | Per-launch random password through `BELLU_PASSWORD`, credential added in `session.webRequest.onBeforeSendHeaders` for the Server_URL origin | No auth on loopback | Any local program could otherwise call the API, which runs tools and reads keys. |

## Repository layout

```
desktop/
  package.json
  electron-builder.config.ts
  electron.vite.config.ts
  tsconfig.json
  README.md
  resources/            icons (from brand-bellu-code), splash.html, error.html
  scripts/
    build.ts            ordered build (web → embed → go → electron → package)
    check-binary.ts     fails when the bundled binary is missing or wrong target
  src/
    main/
      index.ts          app entry, single instance, lifecycle
      server/
        port.ts         free port
        supervisor.ts   spawn, health check, restart policy, shutdown
        credentials.ts  password generation
      windows/
        main-window.ts  creation, navigation policy, permissions
        state.ts        window state store
        splash.ts
        error.ts
      menu.ts
      ipc.ts            handlers with argument validation
      protocol.ts       bellu:// deep links
      updater.ts
      logging.ts        rotation and redaction
    preload/
      index.ts          contextBridge API, sets data-desktop-platform
    shared/
      bridge.ts         types shared by main and preload
  test/                 unit tests (vitest)
  e2e/                  Playwright Electron tests
```

## Components

### Server supervisor (`main/server/supervisor.ts`)

A small state machine: `idle → starting → ready → stopping → stopped`, with `failed` reachable from `starting` and `ready`.

- **Start.** `spawn(binaryPath, ["serve", "--hostname", "127.0.0.1", "--port", String(port)], { cwd: homedir, env: { ...process.env, BELLU_PASSWORD: password }, stdio: ["ignore", "pipe", "pipe"] })`. Stdout and stderr go to the log file and to a 50-line ring buffer for the error window.
- **Binary path.** Packaged: `process.resourcesPath/bin/bellu[.exe]`. Development: `BELLU_BIN` or `../dist/bellu`.
- **Ready check.** Poll `GET /api/info` every 100 ms with the credential, timeout 30 s. A response also confirms that the process on the port is ours, because the credential must match.
- **Restart policy.** On unexpected exit, restart with backoff 250 ms, 500 ms, 1 s. More than 3 restarts in 60 s moves to `failed`. If the port is taken at start (exit before ready with an address-in-use message), choose a new port and retry once without counting it as a restart.
- **Port change on restart.** After a restart the Server_URL can keep the same port in all cases except address-in-use. If it changes, the Main_Window reloads at the new origin.
- **Shutdown.** SIGTERM (on Windows, `taskkill /T` without `/F` first), then SIGKILL after 5 s.
- **No orphans.** Node has no parent-death signal or job-object API, so two layers are used. (a) The supervisor runs shutdown from `before-quit`, `will-quit`, `SIGINT`, `SIGTERM` and `process.on("exit")`. (b) The supervisor sets `BELLU_PARENT_PID` to the Electron process id, and task 2.4 adds a watcher to `cmd/bellu/serve.go` that shuts the server down when that process is gone. Layer (b) also covers a force-killed Electron on all three systems, and keeps the logic in one place.

### Credentials (`main/server/credentials.ts`)

`crypto.randomBytes(32).toString("base64url")`, held only in memory. `session.defaultSession.webRequest.onBeforeSendHeaders` adds the credential only for URLs whose origin equals the Server_URL origin. The exact header or cookie form is set after task 3.1 (Open Point 1). Event-stream (SSE) requests go through the same session, so they carry the credential too.

### Main window (`main/windows/main-window.ts`)

```ts
new BrowserWindow({
  ...state,                       // restored bounds
  show: false,                    // shown on ready-to-show
  backgroundColor,                // from Bellu_App theme tokens, by nativeTheme
  titleBarStyle: process.platform === "darwin" ? "hiddenInset" : "default",
  webPreferences: {
    preload,
    contextIsolation: true,
    nodeIntegration: false,
    sandbox: true,
    webSecurity: true,
  },
})
```

- `will-navigate` and `will-redirect`: allow when `new URL(url).origin === serverOrigin`, otherwise prevent, and for `http`/`https` call `shell.openExternal`.
- `setWindowOpenHandler`: always `{ action: "deny" }`, with the same external-link rule.
- `session.setPermissionRequestHandler` and `setPermissionCheckHandler`: allow only `clipboard-sanitized-write`.
- A Content-Security-Policy is **not** added by the shell. The Go server owns the policy so the browser and desktop behave the same.

### Preload bridge (`preload/index.ts`)

```ts
interface BelluDesktop {
  platform: "darwin" | "win32" | "linux"
  version: string
  openDirectory(): Promise<string | null>
  openExternal(url: string): Promise<void>
  showItemInFolder(path: string): Promise<void>
  onUpdateStatus(cb: (s: UpdateStatus) => void): () => void
  installUpdate(): Promise<void>
}
```

Each method calls `ipcRenderer.invoke` on a fixed channel name. Handlers in `main/ipc.ts` check `event.senderFrame.url` has the Server_URL origin, then validate arguments (`openExternal`: parsed URL, protocol `http:` or `https:`; `showItemInFolder`: absolute path, must exist). The preload also sets `document.documentElement.dataset.desktopPlatform` on `DOMContentLoaded`.

### Changes to the Bellu_App (kept minimal)

Two small, additive changes in `web/packages/app`, both inert in a browser:

1. A `desktop.ts` helper: `export const desktop = () => (window as any).belluDesktop as BelluDesktop | undefined`, with the type imported from a tiny shared `.d.ts`.
2. The directory chooser calls `desktop()?.openDirectory()` first. The header gets left padding under `[data-desktop-platform="darwin"]` for the traffic lights.

### Menu (`main/menu.ts`)

Built from Electron roles so the OS provides localisation and shortcuts. Custom items: New Window (`CmdOrCtrl+Shift+N`), Open Logs, Documentation. Before choosing accelerators, task 5.4 lists the shortcuts the Bellu_App registers and removes conflicts (Requirement 5.6).

### Deep links (`main/protocol.ts`)

`app.setAsDefaultProtocolClient("bellu")`. macOS uses `open-url`; Windows and Linux use the `second-instance` argv. Only `bellu://open?path=` is handled. The path must be absolute and a directory. The Main_Process sends it to the page with a message `desktop:open-project`, and the Bellu_App handler calls its existing open-project action. Unknown hosts are ignored.

### Updater (`main/updater.ts`)

`electron-updater` with `autoDownload: true`, `autoInstallOnAppQuit: true`. Disabled unless `app.isPackaged` and the feed is set, or when `BELLU_DESKTOP_NO_UPDATE=1`. Status events are forwarded to the page through the preload.

### Logging (`main/logging.ts`)

`electron-log` with file transport (5 MB, 5 files). A redaction function runs on every line: it removes the generated password, `Authorization:` header values and strings matching `sk-…`/`Bearer …` patterns. The Bellu_Server's own output is passed through the same function before it is written.

### Build pipeline (`desktop/scripts/build.ts`)

1. `pnpm -C web install --frozen-lockfile && pnpm -C web build` (this also runs `clientgen`).
2. Copy `web/packages/app/dist` to `internal/webui/dist` (same as `make web-embed`).
3. `GOOS/GOARCH go build -trimpath -tags embedweb -ldflags "-X main.version=<v>" -o desktop/build/bin/bellu[.exe] ./cmd/bellu`. Cross-compiling works for the Go server except where it embeds `bellu-scan`; `internal/scanners/sandbox/embedded/bellu-scan` is per-target, so the script builds or fetches the matching scanner binary first and fails with a clear message if it is absent.
4. `electron-vite build`.
5. `electron-builder` with `extraResources: [{ from: "build/bin", to: "bin" }]`.
6. `check-binary.ts` runs before step 5 and opens the file header (ELF, Mach-O, PE and architecture) to confirm it matches the target.

### Packaging config

`appId: ai.bellucode.desktop`, `productName: Bellu Code`, `asar: true`, `files` limited to `out/**`. Targets as in Requirement 6.3. macOS: hardened runtime and entitlements file with only `com.apple.security.cs.allow-jit` not needed, so none are enabled beyond the defaults. Signing reads `CSC_LINK`, `CSC_KEY_PASSWORD`, `APPLE_ID`, `APPLE_APP_SPECIFIC_PASSWORD`, `APPLE_TEAM_ID`; when unset, `identity: null` and a warning lists the skipped steps.

## Data and paths

The Desktop_App keeps only its own small state in Electron's `userData` directory: `window-state.json`. All product data stays where the CLI keeps it (`~/.config/bellucode`, `~/.local/share/bellu`), so the desktop app and `bellu` CLI share sessions and settings.

## Error handling

| Case | Behaviour |
| --- | --- |
| Binary missing | Error window: "Bellu server not found" with the expected path. |
| Server not ready in 30 s | Error window with stderr tail, Retry, Open Logs. |
| Server crashes | Restart policy, then the error window. The Main_Window stays open and shows the app's own offline state until the server is back. |
| Port taken | New port and one retry. |
| Update fails | Logged. No dialog. Next check in 6 h. |
| Uncaught main exception | Log and dialog with Restart and Quit. |

## Testing strategy

Unit tests (vitest) use fakes for `child_process`, `electron` and the clock.

| Property or case | What is checked |
| --- | --- |
| Restart limit | For any exit sequence with timestamps, the supervisor moves to `failed` exactly when more than 3 unexpected exits fall within 60 s. (fast-check) |
| Redaction | For any log line and any generated password, the output never contains the password or an `Authorization` value. (fast-check) |
| Navigation policy | For any URL, same-origin is allowed, `http(s)` other origins open externally, everything else is dropped. (fast-check) |
| `openExternal` | Rejects every non-`http(s)` URL, including `file:`, `javascript:`, `smb:` and malformed strings. |
| Window state | Restores bounds when the display exists, falls back to the default when it does not. |
| Build guard | `check-binary` rejects a binary of the wrong OS or architecture and a missing file. |

End-to-end (Playwright `_electron`): launch against a fake-provider server, check Home, send a message, compare the Home screenshot with the browser (Requirement 9.3), quit and assert no `bellu` process remains.

## Risks

- **Orphan processes on forced kill.** Handled by the parent-pid watcher in the Go server (task 2.4). Without it, a force-killed Electron leaves the server running.
- **Scanner binary per target.** The embedded `bellu-scan` binary limits cross-compiling. Release builds run on one runner per OS.
- **Auth form unknown until task 3.1.** If the server only supports a cookie after a login request, the supervisor makes that request once with the Main_Process and stores the cookie in the session.
- **Screenshot comparison flakiness.** Fonts and animations vary. The test waits for fonts and disables animations through `reducedMotion`.

## Implementation notes

Recorded after implementation. Where these differ from the sections above, these win.

### Credentials (task 3.1)

`cmd/bellu/serve.go` uses `auth.New(password)`, which accepts HTTP Basic with user `bellucode` and the password from
`BELLU_PASSWORD` (`cmd/bellu/serveauth_test.go`). The desktop sends `Authorization: Basic …` from
`session.webRequest.onBeforeSendHeaders`, filtered to `http://127.0.0.1:<port>/*`. The event stream uses the same
session, so it is authenticated too. No cookie or login request is needed. Verified: `/api/info` answers 401 without
the header and 200 from the page.

### Differences from the design

- **Splash and error window.** The splash is an inline `data:` page, not `resources/splash.html`. The error window is
  a native message box with Retry, Open Logs and Quit, showing the error and the last 50 stderr lines.
- **bellu-scan.** The CLI release ships `bellu-scan` next to `bellu`, and `bellu` looks there at run time. The desktop
  build does the same (`resources/bin/bellu-scan`) instead of the `belluscan_embed` build tag. Without a binary for the
  target, the build warns and the Scanners screen reports it as not installed.
- **Browser comparison (Requirement 9.3).** Playwright's Chromium is not available on every Linux release (it is not
  on Ubuntu 26.04). The e2e test compares the desktop window with a second Electron window that loads the same URL
  without preload or bridge, which is the same Chromium engine with no desktop code. The first run measured 0 of
  1,024,000 pixels different.
- **Folder chooser (Open Point 4).** The app already has a server-side folder browser (`projects/folder-browser.tsx`,
  `client.fs.dirs`). The desktop adds a "Browse…" button there that opens the native dialog. It is not shown in a
  browser.
- **Deep links.** There is no route per project, so `bellu://open?path=` adds the folder as a project through
  `projectStore.add`. It then shows in the sidebar.
- **Builder config** is `electron-builder.config.cjs`, and the scripts are `.mts`. The package stays CommonJS so
  the main bundle can use `__dirname`.

### Changes outside `desktop/`

- `cmd/bellu/parentwatch.go`, `parentalive_unix.go`, `parentalive_windows.go`, `parentwatch_test.go`, and one line
  in `serve.go`: `BELLU_PARENT_PID` watcher. After `kill -9` of the Electron main process, the server exited within
  about 0.5 s.
- `web/packages/app/src/desktop.ts` (+ test), `projects/folder-browser.tsx` (+ `folder-browser.desktop.test.tsx`),
  `shell/shell-data.tsx` (deep link), `shell/shell.tsx` and `shell/nav-sidebar.tsx` (`data-titlebar` attributes),
  `styles/app.css` (macOS-only title bar rules). All are inert in a browser.
- `.github/workflows/ci.yml` (desktop job), `.github/workflows/desktop-release.yml`, `docs/build.md`.

### Not verified here

- macOS and Windows builds, signing and notarization. Only Linux (AppImage, `.deb`, unpacked) was built and run.
- The new CI jobs have not run on GitHub yet.
- Auto update with a real feed (`BELLU_UPDATE_URL` was not set).
- The macOS title bar inset (`76px`) has not been checked against real traffic lights.
