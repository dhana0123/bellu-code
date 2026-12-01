# Clean-room provenance

bellu-scan is written by the Bellu Code team. The reference tools below were
**studied** (read, run for comparison) and **nothing was copied** from them:
no source file, no rule body, no regular expression, no test fixture.
Requirements 37 and 43.9 govern this record.

## How it is built

- Before each Engine or area was implemented, a Study_Note was written in the
  team's own words at `~/scanner-ref/notes/<area>.md` (outside this repository,
  next to the Reference_Corpus). Each note ends in "Decisions for bellu-scan"
  and a "Reference check" section.
- Every design choice taken from a study is logged in
  `~/scanner-ref/notes/decisions-log.md` as `- [task N.N] <decision> - <reason>`.
- Rules in `rules/` are authored from public standards and vendor
  documentation (CIS benchmarks, cloud provider docs, language and library
  docs, RFCs) and from the team's own fixtures. Every rule carries
  `author` and `source: bellu-code-team` (Req 37.4).
- Fixtures under `testdata/` and in crate `tests/` are written by the team. Where
  an edge case came from a study, the fixture re-creates the behavior with
  new data.
- Dependencies are generic libraries only. No crate from a studied tool is
  used (Req 37.3).
- The reference tools appear in this repository only in prose (this file,
  Markdown docs), benchmarks (`bench/`) and tests, as names of tools that the
  benchmark or a reference check compares against.

## Studied per area

| Area (Study_Note) | Studied | What was taken |
| --- | --- | --- |
| Workspace and CI layout (`workspace.md`) | trivy, syft, grype, Foxguard repository layout and CI | Ideas: crate split, shared CI script |
| Finding model, dedupe, severity (`finding.md`) | gitleaks, trivy, syft, grype report models and fingerprints | Ideas: stable fingerprint inputs, SARIF and JSON field choices |
| Config and ignores (`config.md`) | gitleaks, semgrep, trivy configuration and ignore files | Ideas: precedence order, per-rule allowlists, inline ignore comments |
| Walker (`walker.md`) | Foxguard, osv-scalibr, trivy walkers | Ideas: ignore handling, size and depth limits, symlink policy |
| Cache (`cache.md`) | trivy cache, Foxguard cache | Ideas: content-hash keys, versioned entries, corruption tolerance |
| Rule formats and loading (`rules.md`) | gitleaks, semgrep, trivy-checks rule formats | Ideas: required metadata, load-time validation, example harness |
| Output writers (`output.md`) | gitleaks, trivy, syft report writers | Ideas: SARIF, CycloneDX and SPDX field mapping |
| CLI and exit codes (`cli.md`) | gitleaks, trivy, grype command lines | Ideas: exit code and flag conventions |
| Secrets Engine (`secrets.md`) | gitleaks, trufflehog, Foxguard | Ideas: keyword prefilter, entropy gate, decoding, verification safety |
| SBOM and licenses (`sbom.md`) | syft, osv-scalibr, trivy, grype | Ideas: lockfile coverage, edge cases, SPDX normalization |
| Vuln Engine (`vuln.md`) | grype, trivy, osv-scanner, osv-scalibr | Ideas: per-ecosystem version ordering, OSV event walk, alias grouping |
| IaC Engine (`iac.md`) | trivy, trivy-checks, checkov, kics | Ideas: type sniffing, bounded evaluation, per-resource suppression |
| SAST Engine (`sast.md`) | Foxguard, semgrep, trivy, kics | Ideas: pattern matching and taint design, rule metadata |
| Crypto Engine (`crypto.md`) | Foxguard, semgrep, trivy and the other tools (coverage survey) | Ideas: key and certificate checks, algorithm policy |
| AI Engine (`ai.md`) | Foxguard, semgrep, osv-scalibr, syft (coverage survey) | Ideas: what is checkable offline, limits |

"Ideas" means behaviors, edge cases and design trade-offs described in the
team's own words. Each note's "Decisions for bellu-scan" section lists what
bellu-scan adopts, does differently and skips.

## Mechanical checks

`scripts/ci.sh provenance` runs `tools/provenance-check`:

1. **Forbidden names.** A reference tool name (gitleaks, trufflehog, semgrep,
   trivy, kics, checkov, syft, grype, osv-scanner, osv-scalibr, foxguard,
   0security) in source, rules, manifests or scripts fails the build.
   Allowed: Markdown files, `docs/`, `bench/`, `tools/bench/`, `testdata/`, `tests/` folders,
   `tests.rs` modules and `tools/provenance-check/`.
2. **Copied code.** Sources and rules are compared with the Reference_Corpus
   (`~/scanner-ref`, or `$BELLU_SCAN_REFERENCE`) by normalized-line shingles.
   A window of 8 consecutive lines, or a run of 5 consecutive lines of 25 or
   more characters, that also appears in a reference file fails the build and
   prints both paths. Comment, import and package lines are ignored. When the
   corpus is absent (CI runners) the check prints a notice and is skipped.
3. **Reviewed exceptions.** `tools/provenance-check/allow-copied.txt` lists
   files whose overlap is public factual data (standard OID tables, grammar
   node names), each with a reason.

Last full local run against `~/scanner-ref`: no copied runs outside the
reviewed exceptions, no forbidden names.
