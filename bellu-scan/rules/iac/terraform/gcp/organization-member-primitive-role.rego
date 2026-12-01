# METADATA
# title: "IAM member at organization level has a primitive role"
# custom:
#   id: iac.gcp.organization-member-primitive-role
#   severity: medium
#   description: "IAM member at organization level has a primitive role. Owner and editor include far more permissions than most users need."
#   resolution: "Use a predefined or custom role."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.organization_member_primitive_role
import rego.v1

deny contains res if {
	input.type == "google_organization_iam_member"
	vals := [v |
		c1 := input.attributes["role"]
		v := c1
		v != null
	]
	some v in vals
	v in {"roles/owner", "roles/editor"}
	res := {"msg": sprintf("%s: %s", [input.address, "IAM member at organization level has a primitive role"])}
}
