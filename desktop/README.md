# Bellu Code Desktop

The desktop app is an Electron shell around the `bellu` server. It starts `bellu serve` on a random loopback port,
opens a window on the web app that server embeds, and adds native features: menu, folder dialog, window state,
single instance, `bellu://` links, logs and auto update. The UI is the web app in `web/packages/app`, unchanged, so
the desktop and browser look and behave the same.

Spec: `.kiro/specs/bellu-desktop-app/`.

## Requirements

Go (see `go.mod`), Node 22, pnpm 10. Rust only if you want `bellu-scan` bundled.

## Development

```bash
cd desktop
pnpm install --ignore-workspace
pnpm build          # web app -> embedded bellu binary in build/bin -> Electron code in out/
pnpm exec electron . # run it (add --no-sandbox when running as root or in a container)
```

To work against a server you run yourself instead of the bundled one:

```bash
go run ./cmd/bellu serve --port 4096            # in the repo root, with BELLU_PASSWORD=... if you like
BELLU_DESKTOP_SERVER_URL=http://127.0.0.1:4096 BELLU_DESKTOP_SERVER_PASSWORD=... pnpm dev
```

`pnpm build -- --skip-web` reuses an existing `web/packages/app/dist`.

## Packaging

```bash
pnpm pack           # = build + electron-builder for this machine
BELLU_TARGET=darwin-arm64 BELLU_VERSION=1.2.3 pnpm pack
```

Output goes to `desktop/dist/`: `.dmg` and `.zip` on macOS, an NSIS `.exe` on Windows, AppImage and `.deb` on Linux.
`bellu` (and `bellu-scan` when available) are placed in `resources/bin`, outside `app.asar`. The build stops if the
`bellu` binary is missing or built for another OS or CPU.

| Variable | Meaning |
| --- | --- |
| `BELLU_TARGET` | `linux-x64`, `linux-arm64`, `darwin-x64`, `darwin-arm64`, `windows-x64`, `windows-arm64`. Default: this machine. Installers for macOS must be built on macOS. |
| `BELLU_VERSION` | Version stamped into the binary and the app. Default: `package.json`. |
| `BELLU_SCAN_BIN` | Prebuilt `bellu-scan` for the target. Default: `bellu-scan/target/release/bellu-scan` for host builds; otherwise skipped. |
| `BELLU_DESKTOP_UPDATE_URL` | Update feed. Default: the GitHub releases of `dhana0123/bellu-code`. A URL switches to a generic host; `none` builds an app that never checks. |
| `CSC_LINK`, `CSC_KEY_PASSWORD` | Signing certificate (macOS and Windows). |
| `APPLE_ID`, `APPLE_APP_SPECIFIC_PASSWORD`, `APPLE_TEAM_ID` | macOS notarization. |

Without signing variables the build produces unsigned packages and prints which steps it skipped.

### Updates

Pushing a `vX.Y.Z` tag runs `.github/workflows/release.yml`, which attaches the installers and the update feed
(`latest*.yml`, `*.blockmap`, macOS `.zip`) to the GitHub release. Installed apps check at start and every six hours.
Windows, Linux and signed macOS builds download the update and show "Restart to update". Unsigned macOS builds
cannot install updates (macOS checks the signature), so they show "Download", which opens the release page.
Settings > General > Updates checks on demand. `BELLU_DESKTOP_NO_UPDATE=1` turns checks off at run time.

### Windows installer from Linux

Needs `wine` (for NSIS), `gcc-mingw-w64-x86-64`/`g++-mingw-w64-x86-64` and `rustup target add x86_64-pc-windows-gnu`.

```bash
cd bellu-scan
CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER=x86_64-w64-mingw32-gcc \
CC_x86_64_pc_windows_gnu=x86_64-w64-mingw32-gcc CXX_x86_64_pc_windows_gnu=x86_64-w64-mingw32-g++ \
  cargo build --release --locked -p bellu-scan-cli --bin bellu-scan --target x86_64-pc-windows-gnu
cd ../desktop
BELLU_TARGET=windows-x64 BELLU_SCAN_BIN=$PWD/../bellu-scan/target/x86_64-pc-windows-gnu/release/bellu-scan.exe pnpm pack
```

## Runtime

| Variable | Meaning |
| --- | --- |
| `BELLU_DESKTOP_SERVER_URL` | Use this server and do not start one. |
| `BELLU_DESKTOP_SERVER_PASSWORD` | Password for that server (sent as HTTP Basic, user `bellucode`). |
| `BELLU_BIN` | Path to the `bellu` binary to start. |
| `BELLU_DESKTOP_NO_UPDATE=1` | Turn update checks off. |

The app shares config and data with the CLI (`~/.config/bellucode`, `~/.local/share/bellu`). Each launch creates a
random password, passes it to the server in `BELLU_PASSWORD`, and adds it only to requests for the server's origin.
The server gets `BELLU_PARENT_PID` and shuts down when the app's process is gone, including after a force quit.

Logs: Help → Open Logs (`main.log`, rotated at 5 MB, 5 files, secrets removed).

## Tests

```bash
pnpm test                 # unit tests (vitest + fast-check)
pnpm build && xvfb-run -a pnpm e2e   # Playwright drives the app against a scripted fake provider
BELLU_DESKTOP_EXECUTABLE=$PWD/dist/linux-unpacked/bellu-code xvfb-run -a pnpm e2e   # the packaged app
```

The end-to-end test checks that Home renders, the bridge exposes only its documented methods, unauthenticated
requests are refused, Home matches a plain Chromium window pixel for pixel (at most 0.1 % may differ), a message
gets the scripted reply, external links do not open in the app, and no `bellu serve` process is left after quit.
Screenshots are saved in `test-results/`.
