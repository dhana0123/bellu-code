# Benchmark_Suite

Hand-written fixtures (our own, no third-party code) with labelled true positives, and a runner that scores bellu-scan and any installed reference tools against them.

- `fixtures/<engine>/<project>/expected.json`: labels as `{class, file, line[, alt_lines]}` or, for `sbom`, `{class, name, version}`.
- `thresholds.json`: recorded minimum recall and precision per engine; `tolerance_points` is the allowed drop (Requirement 39.6).
- `reports/report.{md,json}`: last full run (recall, precision, seconds, differences vs each reference tool).

```sh
cargo build -p bellu-scan-cli -p bellu-scan-bench
# CI gate: bellu-scan only, exit 1 when recall or precision falls below thresholds.json
target/debug/bellu-scan-bench --check
# Full report. Reference tools are found in $BELLU_BENCH_REF_BIN (colon list) and PATH;
# a missing tool is reported as not_run and the exit code stays 0.
BELLU_BENCH_REF_BIN=$HOME/scanner-ref/bin target/debug/bellu-scan-bench
# Record the current scores as the new thresholds (after an intended change).
target/debug/bellu-scan-bench --update-thresholds
```

Reference tools run only as subprocesses and are never vendored. Comparisons: gitleaks (secrets), syft (sbom), trivy config (iac), semgrep (code, crypto; needs the semgrep CLI and network for `--config auto`). `ai` has no external tool; `vuln` has no corpus yet (needs a pre-filled Advisory_Cache, follow-up).
