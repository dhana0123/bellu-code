# Bellu Code

Single Go module (`github.com/dhana0123/bellu-code`) with a Rust scanner workspace and a pnpm web workspace.

## Install

Download the desktop app for Windows, macOS or Linux from the
[latest release](https://github.com/dhana0123/bellu-code/releases/latest). The installers are not signed yet, so
Windows and macOS show a warning on first launch; [docs/install.md](docs/install.md) explains how to open the app
and how updates work.

## Build

    go build -trimpath -o dist/bellu ./cmd/bellu

See [docs/build.md](docs/build.md) for external dependencies and the full build.

## License

Copyright (c) 2025 Bellu Technologies Pvt Ltd. Released under the MIT License; see [LICENSE](LICENSE).
