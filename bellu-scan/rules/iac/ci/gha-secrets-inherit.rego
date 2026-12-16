# METADATA
# title: "Reusable workflow inherits all secrets"
# custom:
#   id: iac.ci.gha-secrets-inherit
#   severity: medium
#   description: "A job that calls a reusable workflow sets `secrets: inherit`, which hands every secret of the caller to the called workflow."
#   resolution: "Pass only the secrets the called workflow needs, by name."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.ci.gha_secrets_inherit
import rego.v1
deny contains res if {
	some id, job in input.jobs
	job.secrets == "inherit"
	res := {
		"msg": sprintf("job %s passes all secrets to the called workflow", [id]),
		"path": ["jobs", id, "secrets"],
	}
}
