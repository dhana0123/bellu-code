# Scan fixtures
Offline, deterministic inputs for scanner tests. No secrets that are real.

| Dir | Used by |
|---|---|
| `iac/` | `iac_fixtures_test.go` (IaC scanner fixtures) |
| `secrets/` | `secrets_corpus_test.go` (secret detection corpus) |

The package-manifest repos and the OCI image fixture (`repos/`, `images/`) were removed
with the legacy `syft` and `vulnmatch` scanners. They remain in git history.
