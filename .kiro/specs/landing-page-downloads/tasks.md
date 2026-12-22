# Implementation Plan: Landing Page Downloads

## Overview

Order: asset staging script, desktop workflow publish job, release workflow race fix, release checker, landing page, then a test release. Paths in tasks 1 to 5 are relative to bellu-code-next (`/home/ubuntu/bellu-code-next`); paths in tasks 6 and 7 are relative to bellu-code-website (`/home/ubuntu/bellu-code-website`). Property tests use `fast-check` for the website and table-driven shell tests for the scripts. Tasks marked `*` are optional.

## Tasks

- [ ] 1. Stable asset staging
  - [ ] 1.1 Create `script/stage-desktop-assets`
    - Input: installer directory and version; copy each versioned file to its stable name per the design table; exit non-zero when a mapped file is missing; never overwrite the versioned file
    - _Requirements: 2.1, 2.2, 2.3_
  - [ ] 1.2 Write shell tests with fixture directories
    - **Property 1: Stable names carry no version**
    - **Property 2: Stable copies are identical**
    - **Validates: Requirements 2.1, 2.2**

- [ ] 2. Desktop workflow publish job
  - [ ] 2.1 Update the build matrix in `.github/workflows/release.yml`
    - Replace the retiring `macos-13` runner after checking current GitHub runner docs; keep upload artifact names `desktop-<target>`
    - _Requirements: 1.2_
  - [ ] 2.2 Add the `publish` job
    - `needs: build`; `contents: write`; fail naming failed targets; download artifacts; run the staging script; write `SHA256SUMS-desktop`; create the release if missing (`--prerelease` when the version has `-`); `gh release upload --clobber`
    - _Requirements: 1.1, 1.2, 1.3, 1.5, 1.6, 1.7, 2.4, 4.1, 4.2_
  - [ ] 2.3 Write a workflow test with a stub `gh`
    - **Property 3: Missing target publishes nothing**
    - **Validates: Requirements 1.2, 2.3**

- [ ] 3. Merge desktop-release into release (single workflow, single publish)
  - [ ] 3.1 Change the `publish` step in `.github/workflows/release.yml`
    - Create the release if missing, otherwise `gh release upload --clobber`; never delete assets it did not add
    - _Requirements: 1.3, 1.4_

- [ ] 4. Release asset checker
  - [ ] 4.1 Create `script/check-release-assets`
    - Take a version; use `gh release view --json assets`; fail on a missing Stable_Asset or checksum file, or a checksum mismatch between a Stable_Asset and its Versioned_Asset
    - _Requirements: 4.3_
  - [ ] 4.2 Write tests with a stub `gh`
    - **Validates: Requirements 4.3**

- [ ] 5. Checkpoint
  - Run the shell tests and `actionlint` on the workflow; ask the user if anything fails

- [ ] 6. Landing page
  - [ ] 6.1 Update the Download section in `index.html`
    - Desktop `href` is the Windows Latest_URL; add the "Other platforms" list, "All releases" and "Checksums" links; Terminal card install commands; Mobile "Coming soon" with no link; unsigned build note
    - _Requirements: 3.1, 3.5, 3.6, 3.7, 3.8, 5.1, 5.2_
  - [ ] 6.2 Add `src/downloads.js`
    - One base URL constant; `pickAsset(userAgent, platform, arch)` returns a Stable_Asset URL; Windows fallback; wire it into `src/main.js` to set the Desktop button `href` and label; add copy buttons for the install commands
    - _Requirements: 3.4_
  - [ ] 6.3 Write property test for platform picking
    - **Property 5: OS detection total**
    - **Validates: Requirements 3.4**
  - [ ] 6.4 Create `script/check-links.mjs` and run it before `npm run build`
    - Fail on a download link with a version number or a file name outside the seven allowed names
    - _Requirements: 3.1, 4.4_
  - [ ] 6.5 Write property test for the link checker
    - **Property 4: Link checker accepts only stable links**
    - **Validates: Requirements 3.1, 4.4**

- [ ] 7. Deploy the website
  - [ ] 7.1 Deploy to Vercel after the test release in task 8 passes, so no button points at missing files
    - _Requirements: 3.2_

- [ ] 8. Test release
  - [ ] 8.1 Run `release` and `release` with `workflow_dispatch` version `0.0.1-rc1`
    - Confirm all ten build jobs pass, run `script/check-release-assets 0.0.1-rc1`, install on Windows and Linux, then delete the test release and tag
    - **Validates: Requirements 1.1 to 1.7, 2.1 to 2.4, 4.1 to 4.3**
  - [ ] 8.2 Confirm the real versioned file names match the mapping table in `script/stage-desktop-assets`; fix the script if they do not
    - _Requirements: 2.2_

- [ ] 9. First public release
  - [ ] 9.1 Tag `v0.1.0` after the user approves, then confirm each Latest_URL downloads the file
    - _Requirements: 3.2, 3.3_

- [ ] 10. Final checkpoint
  - Run all tests and ask the user if anything fails
