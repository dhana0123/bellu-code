# Requirements Document

## Introduction

The landing page (`/home/ubuntu/bellu-code-website`) has Download buttons that link to the generic GitHub Releases page or to the README. Visitors cannot download an installer. The `desktop-release` workflow builds desktop installers but only stores them as expiring workflow artifacts. This feature publishes the installers on each GitHub Release under fixed file names, so the landing page can always link to the latest release without edits.

The work spans two repositories:

- **bellu-code-next** (`/home/ubuntu/bellu-code-next`, remote `dhana0123/bellu-code`): the release workflows.
- **bellu-code-website** (`/home/ubuntu/bellu-code-website`): the landing page.

## Glossary

- **Release_Repo**: The GitHub repository `dhana0123/bellu-code`.
- **Release**: A GitHub Release created from a tag `v<version>`.
- **Desktop_Workflow**: `.github/workflows/desktop-release.yml`.
- **CLI_Workflow**: `.github/workflows/release.yml`.
- **Versioned_Asset**: An installer named `bellu-code-<version>-<os>-<arch>.<ext>`, as produced by electron-builder.
- **Stable_Asset**: A copy of a Versioned_Asset whose name has no version, for example `bellu-code-windows-x64.exe`.
- **Latest_URL**: `https://github.com/dhana0123/bellu-code/releases/latest/download/<Stable_Asset name>`.
- **Landing_Page**: `index.html` and `src/main.js` in bellu-code-website.
- **Prerelease**: A Release whose version contains `-`, for example `0.1.0-rc1`.

## Requirements

### Requirement 1: Publish desktop installers

**User Story:** As a maintainer, I want a tag to publish the desktop installers, so that I do not upload them by hand.

#### Acceptance Criteria

1. WHEN a tag `v<version>` is pushed, THE Desktop_Workflow SHALL attach every desktop installer it built to the Release for that tag.
2. THE Desktop_Workflow SHALL publish only when all five targets (linux-x64, linux-arm64, darwin-x64, darwin-arm64, windows-x64) built successfully.
3. IF the Release does not exist when the Desktop_Workflow publishes, THEN THE Desktop_Workflow SHALL create it.
4. IF the Release already exists, THEN THE Desktop_Workflow SHALL add its files to it and SHALL NOT remove or rename files added by the CLI_Workflow.
5. WHEN the same tag is published again, THE Desktop_Workflow SHALL replace existing desktop files of the same name.
6. THE Desktop_Workflow SHALL publish a file `SHA256SUMS-desktop` listing the SHA-256 of every desktop file in the Release.
7. WHERE the version contains `-`, THE Desktop_Workflow SHALL mark the Release as a Prerelease.

### Requirement 2: Stable file names

**User Story:** As a landing page owner, I want file names that do not change between versions, so that links never need editing.

#### Acceptance Criteria

1. FOR every Versioned_Asset, THE Desktop_Workflow SHALL publish a Stable_Asset with identical content.
2. THE Stable_Asset names SHALL be exactly:
   - `bellu-code-windows-x64.exe`
   - `bellu-code-mac-arm64.dmg`
   - `bellu-code-mac-x64.dmg`
   - `bellu-code-linux-x64.AppImage`
   - `bellu-code-linux-x64.deb`
   - `bellu-code-linux-arm64.AppImage`
   - `bellu-code-linux-arm64.deb`
3. IF a Stable_Asset cannot be produced for a built target, THEN THE Desktop_Workflow SHALL fail and publish nothing.
4. THE SHA256SUMS-desktop file SHALL list the Stable_Assets as well as the Versioned_Assets.

### Requirement 3: Latest release on the Landing_Page

**User Story:** As a visitor, I want the Download button to give me the newest installer, so that I never get an old version.

#### Acceptance Criteria

1. THE Landing_Page SHALL link every installer download to a Latest_URL and SHALL NOT contain a version number in any download link.
2. WHEN a new non-prerelease Release is published, THE Landing_Page SHALL serve the new files with no change to its source.
3. A Prerelease SHALL NOT change what a Latest_URL returns.
4. THE primary Desktop button SHALL link to the Stable_Asset for the visitor's operating system, detected from the browser, and SHALL fall back to the Windows installer when detection fails.
5. THE Landing_Page SHALL show a link to all platforms and to the Release list.
6. THE Landing_Page SHALL show the Terminal install commands for `install.sh` and `install.ps1`.
7. THE Landing_Page SHALL mark Mobile as "Coming soon" and SHALL NOT link it to a download.
8. WHERE JavaScript is disabled, THE Desktop button SHALL still link to a working download.

### Requirement 4: Checks before release

**User Story:** As a maintainer, I want a way to test the pipeline without publishing a public release.

#### Acceptance Criteria

1. WHEN the Desktop_Workflow runs from `workflow_dispatch` with a Prerelease version, THE Desktop_Workflow SHALL publish a Prerelease.
2. THE Desktop_Workflow SHALL fail with a message naming the failed targets when any target fails.
3. A script `script/check-release-assets` SHALL take a version and exit non-zero when a Stable_Asset or a SHA256SUMS file is missing from the Release, or when a Stable_Asset does not match its Versioned_Asset checksum.
4. A script in bellu-code-website SHALL exit non-zero when a download link contains a version number or a name that is not in Requirement 2.

### Requirement 5: Unsigned build disclosure

**User Story:** As a visitor, I want to know why my OS warns about the installer.

#### Acceptance Criteria

1. WHILE signing secrets are not configured, THE Landing_Page SHALL show a note that the installers are unsigned and that Windows SmartScreen or macOS Gatekeeper may warn.
2. THE note SHALL link to the checksum file of the Release.
