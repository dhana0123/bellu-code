# METADATA
# title: "Project-wide service account impersonation role"
# custom:
#   id: iac.gcp.project-binding-sa-impersonation-role
#   severity: medium
#   description: "Project-wide service account impersonation role. The members can act as every service account in the project."
#   resolution: "Grant the role on one service account."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.project_binding_sa_impersonation_role
import rego.v1

deny contains res if {
	input.type == "google_project_iam_binding"
	vals := [v |
		c1 := input.attributes["role"]
		v := c1
		v != null
	]
	some v in vals
	v in {"roles/iam.serviceAccountUser", "roles/iam.serviceAccountTokenCreator"}
	res := {"msg": sprintf("%s: %s", [input.address, "Project-wide service account impersonation role"])}
}
