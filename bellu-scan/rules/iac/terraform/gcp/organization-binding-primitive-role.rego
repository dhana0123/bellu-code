# METADATA
# title: "IAM binding at organization level has a primitive role"
# custom:
#   id: iac.gcp.organization-binding-primitive-role
#   severity: medium
#   description: "IAM binding at organization level has a primitive role. Owner and editor include far more permissions than most users need."
#   resolution: "Use a predefined or custom role."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.gcp.organization_binding_primitive_role
import rego.v1

deny contains res if {
	input.type == "google_organization_iam_binding"
	vals := [v |
		c1 := input.attributes["role"]
		v := c1
		v != null
	]
	some v in vals
	v in {"roles/owner", "roles/editor"}
	res := {"msg": sprintf("%s: %s", [input.address, "IAM binding at organization level has a primitive role"])}
}
