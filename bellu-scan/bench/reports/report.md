# bellu-scan benchmark report

bellu-scan: `bellu-scan 0.1.0 (rule pack 2025.1.0)`

## Reference tools

| Tool | Status | Version |
|---|---|---|
| checkov | not_available |  |
| gitleaks | not_available |  |
| grype | not_available |  |
| kics | not_available |  |
| osv-scanner | not_available |  |
| semgrep | not_available |  |
| syft | not_available |  |
| trivy | not_available |  |
| trufflehog | not_available |  |

## Engines

| Engine | Tool | Status | Recall | Precision | Seconds |
|---|---|---|---|---|---|
| secrets | bellu-scan | ran | 100.0% | 100.0% | 3.615 |
| secrets | gitleaks | not_run |  |  |  |
| sbom | bellu-scan | ran | 100.0% | 100.0% | 2.869 |
| sbom | syft | not_run |  |  |  |
| vuln | bellu-scan | no_corpus | | | |
| iac | bellu-scan | ran | 92.3% | 90.9% | 5.283 |
| iac | trivy | not_run |  |  |  |
| code | bellu-scan | ran | 100.0% | 100.0% | 2.791 |
| code | semgrep | not_run |  |  |  |
| crypto | bellu-scan | ran | 100.0% | 100.0% | 2.960 |
| crypto | semgrep | not_run |  |  |  |
| ai | bellu-scan | ran | 100.0% | 100.0% | 2.666 |
| ai | - | no_reference_tool |  |  |  |

## Differences

### secrets

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- gitleaks: not_run (not installed)

### sbom

- bellu-scan missed: none
- bellu-scan unlabelled findings (false positives): none
- syft: not_run (not installed)

### iac

- bellu-scan missed: s3-public-acl basic/main.tf:3
- bellu-scan unlabelled findings (false positives): basic/pod.yaml:3
- trivy: not_run (not installed)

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
