# METADATA
# title: "Workflow grants write-all permissions"
# custom:
#   id: iac.ci.gha-write-all-permissions
#   severity: high
#   description: "The workflow or a job sets `permissions: write-all`, so the token can change every part of the repository."
#   resolution: "Grant only the scopes the job needs, for example `permissions: contents: read`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
package bellu.iac.ci.gha_write_all_permissions
import rego.v1
deny contains res if {
	input.permissions == "write-all"
	res := {
		"msg": "the workflow sets permissions to write-all",
		"path": ["permissions"],
	}
}

deny contains res if {
	some id, job in input.jobs
	job.permissions == "write-all"
	res := {
		"msg": sprintf("job %s sets permissions to write-all", [id]),
		"path": ["jobs", id, "permissions"],
	}
}
