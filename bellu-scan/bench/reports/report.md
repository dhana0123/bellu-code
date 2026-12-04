# bellu-scan benchmark report

bellu-scan: `bellu-scan 0.1.0 (rule pack 2025.1.0)`

## Reference tools

| Tool | Status | Version |
|---|---|---|
| checkov | not_available |  |
| gitleaks | available | gitleaks version version is set by build process |
| grype | available | grype 0.122.1 |
| kics | not_available |  |
| osv-scanner | available | osv-scanner version: 2.7.1 |
| semgrep | not_available |  |
| syft | available | syft 1.57.2 |
| trivy | available | Version: 0.76.2 |
| trufflehog | not_available |  |

## Engines

| Engine | Tool | Status | Recall | Precision | Seconds |
|---|---|---|---|---|---|
| secrets | bellu-scan | ran | 100.0% | 100.0% | 4.632 |
| secrets | gitleaks | ran | 100.0% | 100.0% | 0.082 |
| sbom | bellu-scan | ran | 100.0% | 100.0% | 3.472 |
| sbom | syft | ran | 100.0% | 77.8% | 1.377 |
| vuln | bellu-scan | ran | 100.0% | 100.0% | 7.013 |
| vuln | grype | not_run |  |  |  |
| vuln | osv-scanner | ran | 100.0% | 100.0% | 0.189 |
| iac | bellu-scan | ran | 100.0% | 100.0% | 4.627 |
| iac | trivy | ran | 78.6% | 90.9% | 1.855 |
| code | bellu-scan | ran | 100.0% | 100.0% | 4.718 |
| code | semgrep | not_run |  |  |  |
| crypto | bellu-scan | ran | 100.0% | 100.0% | 3.473 |
| crypto | semgrep | not_run |  |  |  |
| ai | bellu-scan | ran | 100.0% | 100.0% | 3.607 |
| ai | - | no_reference_tool |  |  |  |

## SBOM comparison on real projects

Agreement is common name and version pairs out of all pairs either tool reports.

| Tool | Status | Repos | Mean agreement | Mean agreement, normalized | At least 10 repos |
|---|---|---|---|---|---|
| syft | ran | 11 | 76.6% | 76.7% | true |
| trivy | ran | 6 | 75.6% | 75.6% | false |

### Per repository vs syft

| Repository | bellu-scan | syft | Common | Agreement | Normalized |
|---|---|---|---|---|---|
| grype | 430 | 439 | 423 | 94.8% | 94.8% |
| syft | 1125 | 1464 | 850 | 48.9% | 48.9% |
| osv-scanner | 578 | 616 | 547 | 84.5% | 84.5% |
| osv-scalibr | 447 | 500 | 295 | 45.2% | 45.2% |
| trivy | 1215 | 1130 | 915 | 64.0% | 64.0% |
| trivy-checks | 213 | 216 | 213 | 98.6% | 98.6% |
| gitleaks | 87 | 88 | 87 | 98.9% | 98.9% |
| trufflehog | 389 | 394 | 384 | 96.2% | 96.2% |
| checkov | 517 | 231 | 220 | 41.7% | 41.9% |
| kics | 498 | 462 | 447 | 87.1% | 87.1% |
| 0security | 1689 | 1786 | 1577 | 83.1% | 83.1% |

- failed: semgrep: exit code -1: 

### Per repository vs trivy

| Repository | bellu-scan | trivy | Common | Agreement | Normalized |
|---|---|---|---|---|---|
| grype | 430 | 359 | 359 | 83.5% | 83.5% |
| trivy-checks | 213 | 171 | 171 | 80.3% | 80.3% |
| gitleaks | 87 | 72 | 72 | 82.8% | 82.8% |
| trufflehog | 389 | 311 | 311 | 79.9% | 79.9% |
| checkov | 517 | 316 | 316 | 61.1% | 61.1% |
| kics | 498 | 343 | 335 | 66.2% | 66.2% |

- failed: syft: exit code 1: To avoid this, populate the local Maven cache before scanning (e.g. run `mvn dependency:resolve`, or `mvn install` for a multi-module project, and cache ~/.m2 in CI).

- failed: osv-scanner: exit code 1: To avoid this, populate the local Maven cache before scanning (e.g. run `mvn dependency:resolve`, or `mvn install` for a multi-module project, and cache ~/.m2 in CI).

- failed: osv-scalibr: exit code -1: 

- failed: trivy: exit code 1: To avoid this, populate the local Maven cache before scanning (e.g. run `mvn dependency:resolve`, or `mvn install` for a multi-module project, and cache ~/.m2 in CI).

- failed: semgrep: exit code 1: To avoid this, populate the local Maven cache before scanning (e.g. run `mvn dependency:resolve`, or `mvn install` for a multi-module project, and cache ~/.m2 in CI).

- failed: 0security: exit code 1: To avoid this, populate the local Maven cache before scanning (e.g. run `mvn dependency:resolve`, or `mvn install` for a multi-module project, and cache ~/.m2 in CI).

## Differences

### secrets

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- vs gitleaks: found only by bellu-scan: none; found only by gitleaks: none; gitleaks unlabelled: none

### sbom

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- vs syft: found only by bellu-scan: none; found only by syft: none; syft unlabelled: bench-app@0.1.0; bench-app@1.0.0

### vuln

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- vs osv-scanner: found only by bellu-scan: none; found only by osv-scanner: none; osv-scanner unlabelled: none
- grype: not_run (patched: exit code 1: [0001] ERROR [31mfailed to load vulnerability db: database does not exist[0m)

### iac

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- vs trivy: found only by bellu-scan: add-remote-url basic/Dockerfile:3; curl-pipe-shell basic/Dockerfile:4; privileged basic/pod.yaml:11; found only by trivy: none; trivy unlabelled: basic/main.tf:6

### code

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- semgrep: not_run (not installed)

### crypto

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- semgrep: not_run (not installed)

### ai

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
