# METADATA
# title: "Workflow does not limit token permissions"
# custom:
#   id: iac.ci.gha-no-permissions
#   severity: medium
#   description: "Neither the workflow nor the job sets a `permissions` key, so the token gets the repository default, which can be read and write."
#   resolution: "Add a top-level `permissions:` block with the least scopes the workflow needs, for example `contents: read`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.ci.gha_no_permissions
import rego.v1
deny contains res if {
	not input.permissions
	some id, job in input.jobs
	not job.permissions
	res := {
		"msg": sprintf("job %s has no permissions key and the workflow sets none", [id]),
		"path": ["jobs", id],
	}
}
