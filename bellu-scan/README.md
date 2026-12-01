# bellu-scan

bellu-scan is a local code security scanner written in Rust. It finds secrets,
vulnerable dependencies, infrastructure-as-code misconfigurations and code
weaknesses, and writes findings as JSON, SARIF, a table, or CycloneDX.

Status: early development. The workspace builds, and the `bellu-scan` binary
only prints its version.

## Build

```sh
cargo build
cargo test
./target/debug/bellu-scan --version
```

The toolchain is pinned in `rust-toolchain.toml`.

## Layout

| Path | Contents |
| ---- | -------- |
| `crates/bellu-scan-finding` | Finding, severity and report types |
| `crates/bellu-scan-config` | Config file, ignore file, inline suppressions |
| `crates/bellu-scan-walker` | Parallel file walker and file limits |
| `crates/bellu-scan-cache` | File-result cache and advisory cache |
| `crates/bellu-scan-rules` | Rule formats and the built-in rule pack |
| `crates/bellu-scan-core` | Engine traits, orchestrator, exit codes |
| `crates/bellu-scan-secrets` | Secrets engine |
| `crates/bellu-scan-sbom` | Lockfile and manifest parsers, dependency graph |
| `crates/bellu-scan-license` | License normalization and policy |
| `crates/bellu-scan-vuln` | Vulnerability matching |
| `crates/bellu-scan-iac` | Dockerfile, Kubernetes and Terraform checks |
| `crates/bellu-scan-sast` | Static analysis: patterns and taint |
| `crates/bellu-scan-crypto` | Cryptography checks |
| `crates/bellu-scan-ai` | AI inventory and agent config checks |
| `crates/bellu-scan-output` | JSON, SARIF, table and CycloneDX writers |
| `crates/bellu-scan-cli` | The `bellu-scan` binary |
| `crates/bellu-scan-rule-tests` | Test-only crate that runs rule corpora |
| `rules/` | Built-in rule pack |
| `schema/` | Versioned JSON schemas |
| `testdata/` | Test fixtures |
| `bench/` | Benchmark scripts |
| `tools/boundary-check` | CI check that nothing refers to a path outside this folder |
| `tools/provenance-check` | CI check: no reference tool names in source or rules, no copied code (see `PROVENANCE.md`) |
| `scripts/ci.sh` | CI steps, shared by every workflow |

## Standalone boundary

This folder is self-contained. No manifest, source file or build script refers
to a path outside it, so it builds and tests from a fresh copy of this folder
alone.

CI enforces this (`.github/workflows/bellu-scan.yml`, steps in `scripts/ci.sh`):

```sh
scripts/ci.sh boundary     # no manifest, source or build-script path outside bellu-scan/
scripts/ci.sh standalone   # copy this folder alone to a temp dir, build and test there
scripts/ci.sh provenance   # forbidden reference names, copied-code check (Req 37)
scripts/ci.sh all          # fmt, clippy, build, test, boundary, provenance, standalone
```

The boundary check skips data folders (`testdata/`, `target/`,
`bench/fixtures/`, `fuzz/corpus/`, `fuzz/artifacts/`). Put scanner corpora
there. A plain string literal that is test data rather than a path bellu-scan
reads may carry a `// boundary-check: allow` comment on the same line; the
marker has no effect on `include_*!` macros, build scripts or manifests.

## License

MIT. See [LICENSE](LICENSE).
