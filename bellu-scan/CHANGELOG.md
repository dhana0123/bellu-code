# Changelog

All notable changes to bellu-scan are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). The CLI and the JSON output schema
are the public contract: a breaking change to either raises the MAJOR version.

## [Unreleased]

### Added

- Cargo workspace skeleton with empty crates for core, engines, output and CLI.
- `bellu-scan` binary that prints its version.
- CI workflow and `scripts/ci.sh`: fmt, clippy, build, test, a standalone-copy
  build and test, and `tools/boundary-check`, which fails on any path outside
  this folder.
