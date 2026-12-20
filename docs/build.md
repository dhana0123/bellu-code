# Building Bellu Code

A fresh clone builds without any other repository.

## External dependencies

| Tool | Version | Used for |
|------|---------|----------|
| Go | 1.27.4 or newer (see `go.mod`) | backend and CLI (`cmd/bellu`) |
| Rust | stable toolchain (cargo) | `bellu-scan` workspace |
| Node | 22 | web build and tests |
| pnpm | current 9 or 10 | `web/` workspace |

## Build command

    go build -trimpath -o dist/bellu ./cmd/bellu

## Checks

    go vet ./...
    go test ./...

## Release build with the web app embedded

    make release

This runs, in order: `pnpm install --frozen-lockfile`, `clientgen`, `typecheck`
and `vite build` in `web/`, copies `web/packages/app/dist` to
`internal/webui/dist` (git-ignored), then runs
`go build -trimpath -tags embedweb -o dist/bellu ./cmd/bellu`. The result
serves the app and the API from one host and port; unknown non-API paths
return `index.html`. `make build` (no tag) produces a binary without the app,
which answers `app_build_missing` for app paths. Use `make web-embed` to
refresh the embedded copy only.

Rust (`bellu-scan/`) and web (`web/`) steps are added to this file as those parts are imported.

## Desktop app

    cd desktop && pnpm install --ignore-workspace && pnpm pack

`desktop/` is an Electron shell that starts the embedded-web `bellu` binary and shows its app in a native window.
`pnpm build` runs, in order: the web build, the copy to `internal/webui/dist`, `go build -tags embedweb` into
`desktop/build/bin`, and the Electron main/preload build. `pnpm pack` then runs electron-builder. It is not part of
the `web/` pnpm workspace and does not change `make build`, `make release` or the `web/` build. See
`desktop/README.md` for targets, signing and environment variables.

## Parity_Suite in CI

The `parity` job in `.github/workflows/ci.yml` runs `go run ./tools/parity -root . -out parity-out` on every push and pull request. It fails unless every check passed, and uploads `parity-report.json`, `parity-report.md` and `parity-screenshots/` as the `parity-report` artifact on every run. The runner builds `bellu-scan` (`cargo build --release -p bellu-scan-cli --bin bellu-scan`) and places it next to the `bellu` binary it starts, so the Scanners screen has a scanner.

Caveat: the browser inventories in `tools/parity/browser/reference-inventory/` were recorded from the Bellu app, not from the Reference_Repo app. The label comparison guards against regressions in the recorded Bellu screens. It is not evidence of label parity with the reference.

## Name_Check fixture exemption
`go run ./tools/namecheck` skips two rules for paths with a `testdata`, `fixtures` or `fixture` directory segment: the `@bellucode/` package-name rule (`CheckPackageNames`) and the single `go.mod` count (`CheckSingleGoMod`). Sample manifests in those directories are not real packages. The forbidden-name, dependency-name, URL and reference-path rules still apply there.

## Running a dev build
`make build-dev` builds `dist/bellu` without embedding `bellu-scan`, and links `bellu-scan/target/release/bellu-scan` to `dist/bellu-scan` when that file exists (otherwise it prints the expected path). At run time `bellu` looks for `bellu-scan` in this order: the `scanner.bellu_scan_path` setting (if set, it is used alone), next to the `bellu` executable, then `<dataDir>/bin/bellu-scan`. A configured path that is not an executable file makes the scanner unavailable.
