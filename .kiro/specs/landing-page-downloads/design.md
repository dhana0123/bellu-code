# Design Document

## Overview

A `v*` tag starts two workflows in `dhana0123/bellu-code`. `release.yml` already publishes the CLI archives. `desktop-release.yml` is extended with a `publish` job that attaches the installers, under both versioned and stable names, to the same Release. The landing page links to `releases/latest/download/<stable name>`. GitHub resolves `latest` to the newest non-prerelease Release, so a new tag changes the download with no website change.

```mermaid
flowchart LR
  T[push tag vX.Y.Z] --> C[release.yml: CLI archives]
  T --> D[desktop-release.yml: 5 builds]
  D --> P[publish job]
  C --> R[(GitHub Release)]
  P --> R
  R --> L[/releases/latest/download/name/]
  W[Landing page button] --> L
```

## Components

### Desktop workflow (`.github/workflows/desktop-release.yml`)

- The `build` matrix keeps its five targets. Fix the Intel Mac runner: `macos-13` is being retired, so use a supported Intel runner (`macos-15-intel`) or cross-build x64 on `macos-14`. Confirm against current GitHub runner docs before editing.
- Each build uploads its files as `desktop-<target>`. Only installers and `latest*.yml` are uploaded, not `.blockmap` files.
- New `publish` job, `needs: build`, `permissions: contents: write`:
  1. Fail with the list of failed targets unless `needs.build.result == 'success'`, using the same `gh api .../jobs` query as `release.yml`.
  2. Download all `desktop-*` artifacts into `out/`.
  3. Run `script/stage-desktop-assets` to create the Stable_Assets by copying (see below).
  4. Write `SHA256SUMS-desktop` over the Versioned and Stable files.
  5. `gh release view "v$VERSION" || gh release create "v$VERSION" --title ... --generate-notes [--prerelease]`.
  6. `gh release upload "v$VERSION" out/* --clobber`.
- The two workflows may race to create the release. Step 5 handles it: if `gh release create` fails because the release exists, the job retries `gh release view` and continues to upload. `release.yml` publish already uses `gh release create` and will be changed the same way (create if missing, otherwise upload with `--clobber`).
- A concurrency group per tag serialises the two publish jobs where possible.

### Asset naming (`script/stage-desktop-assets`)

A POSIX shell script. Input: directory of installers and the version. Mapping from electron-builder output to stable name:

| Versioned pattern | Stable name |
|---|---|
| `bellu-code-<v>-win-x64.exe` | `bellu-code-windows-x64.exe` |
| `bellu-code-<v>-mac-arm64.dmg` | `bellu-code-mac-arm64.dmg` |
| `bellu-code-<v>-mac-x64.dmg` | `bellu-code-mac-x64.dmg` |
| `bellu-code-<v>-linux-x86_64.AppImage` | `bellu-code-linux-x64.AppImage` |
| `bellu-code-<v>-linux-amd64.deb` | `bellu-code-linux-x64.deb` |
| `bellu-code-<v>-linux-arm64.AppImage` | `bellu-code-linux-arm64.AppImage` |
| `bellu-code-<v>-linux-arm64.deb` | `bellu-code-linux-arm64.deb` |

The exact versioned names come from `artifactName` in `desktop/electron-builder.config.cjs` (`${os}-${arch}`), and electron-builder's arch names differ per format (the local build shows `x86_64` for AppImage and `amd64` for deb). The script exits non-zero when any mapped file is missing, and the mapping is verified against real CI output in task 6.

### Landing page (`bellu-code-website`)

- `index.html` Desktop card: `href` set to the Windows Latest_URL (no-JS fallback). `src/main.js` reads `navigator.userAgentData?.platform` or `navigator.userAgent` and rewrites the `href` and label ("Download for macOS", "Download for Linux"). On Mac it selects arm64 or x64 using `userAgentData.getHighEntropyValues(["architecture"])` when available, otherwise arm64.
- A small "Other platforms" list shows every Stable_Asset link, plus "All releases" and "Checksums" links.
- Terminal card shows the two install commands with a copy button.
- Mobile card: "Coming soon", no link.
- A short note on unsigned installers.
- The base URL lives in one constant so the repo name is edited in one place.

### Checks

- `script/check-release-assets <version>` in bellu-code-next: uses `gh release view --json assets` and compares names and checksums.
- `script/check-links.mjs` in bellu-code-website: parses `index.html` and `src/main.js`, extracts download URLs, and fails when one contains a digit-dot-digit version or a name outside the allowed list. Run in the website build (`npm run build` prebuild step).

## Correctness Properties

### Property 1: Stable names carry no version
For any version string and any set of electron-builder outputs, the staging script produces exactly the seven Stable_Asset names, none of which contain the version.
**Validates: Requirements 2.1, 2.2**

### Property 2: Stable copies are identical
For any staged file, the SHA-256 of the Stable_Asset equals that of its Versioned_Asset.
**Validates: Requirements 2.1, 4.3**

### Property 3: Missing target publishes nothing
For any subset of targets that fails, the publish job uploads zero files.
**Validates: Requirements 1.2, 2.3**

### Property 4: Link checker accepts only stable links
For any URL under `releases/latest/download/`, the link checker accepts it exactly when its file name is one of the seven names.
**Validates: Requirements 3.1, 4.4**

### Property 5: OS detection total
For any user-agent string, the platform picker returns one of the allowed Stable_Asset URLs, and the Windows installer when the platform is unknown.
**Validates: Requirements 3.4**

## Error handling

- A failed build leaves the Release without desktop files and the workflow run shows the failed targets.
- A rerun of a failed publish is safe because upload uses `--clobber`.
- An unsigned build still publishes. Signing is added later by setting the existing `CSC_*` and `APPLE_*` secrets, with no workflow change.

## Testing

- Shell tests for `stage-desktop-assets` and `check-release-assets` run against fixture directories and a stub `gh`.
- `vitest` (or the website's existing runner) tests the platform picker and the link checker, with `fast-check` for Properties 4 and 5.
- End to end: a `workflow_dispatch` run with `0.0.1-rc1` on the real repo, then `check-release-assets 0.0.1-rc1`, then deletion of the test release.

## Out of scope

- Code signing and notarization certificates.
- The mobile app.
- Auto-update feed (`BELLU_DESKTOP_UPDATE_URL`) and `latest*.yml` hosting.
