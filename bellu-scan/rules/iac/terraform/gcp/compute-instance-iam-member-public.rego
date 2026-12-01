# METADATA
# title: "Compute instance IAM member grants access to everyone"
# custom:
#   id: iac.gcp.compute-instance-iam-member-public
#   severity: high
#   description: "Compute instance IAM member grants access to everyone. allUsers and allAuthenticatedUsers include anyone on the internet."
#   resolution: "Name a specific identity."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.compute_instance_iam_member_public
import rego.v1

deny contains res if {
	input.type == "google_compute_instance_iam_member"
	vals := [v |
		c1 := input.attributes["member"]
		v := c1
		v != null
	]
	some v in vals
	v in {"allUsers", "allAuthenticatedUsers"}
	res := {"msg": sprintf("%s: %s", [input.address, "Compute instance IAM member grants access to everyone"])}
}
