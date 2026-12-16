# Benchmark_Suite

Hand-written fixtures (our own, no third-party code) with labelled true positives, and a runner that scores bellu-scan and any installed reference tools against them.

- `fixtures/<engine>/<project>/expected.json`: labels as `{class, file, line[, alt_lines]}` or, for `sbom`, `{class, name, version}`.
- `thresholds.json`: recorded minimum recall and precision per engine; `tolerance_points` is the allowed drop (Requirement 39.6).
- `fixtures/vuln/<project>/`: lockfiles with labels `{class, name, version, ids}`; `ids` is the advisory id and its aliases, and a finding counts when package, version and one id agree (a leading `v` on the version is ignored).
- `advisories/<project>.json`: the OSV records the vuln corpus is scored against, one `{purl, advisories}` entry per package (an empty list means "answered, clean"). Written for this suite; the `patched` project also holds records that must not apply to its versions.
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

```sh
# SBOM comparison on real projects (at least 10 folders, comma-separated or BELLU_BENCH_REPOS)
target/debug/bellu-scan-bench --engines vuln --repos ~/src/a,~/src/b,...
```
The vuln corpus never touches the network. Before each run the advisories fill bellu-scan's Advisory_Cache under a throw-away `HOME`, and the same records are written as `osv-scalibr/<ecosystem>/all.zip` for osv-scanner (`--offline`). grype scores against its own database (`GRYPE_DB_CACHE_DIR`, no auto update) and is `not_run` without one. The report lists every vulnerability found by only one tool for manual review. With `--repos`, the report compares bellu-scan's package name and version pairs with syft and trivy per project and gives the agreement (pairs both report, out of pairs either reports), exactly and after normalizing name spelling; `meets_minimum_10_repos` says whether enough projects were compared. Without `--repos` that section is `no_repos`.

Reference tools run only as subprocesses and are never vendored. Comparisons: gitleaks (secrets), syft (sbom), trivy config (iac), semgrep (code, crypto; needs the semgrep CLI and network for `--config auto`). vuln: grype and osv-scanner. `ai` has no installed reference tool (the only one named in its Study_Note, Foxguard's agent-config scanner, is not a standalone binary here), so its row stays `no_reference_tool`; add an adapter when one exists.
