# METADATA
# title: "KMS key IAM member grants access to everyone"
# custom:
#   id: iac.gcp.kms-key-iam-member-public
#   severity: critical
#   description: "KMS key IAM member grants access to everyone. allUsers and allAuthenticatedUsers include anyone on the internet."
#   resolution: "Name a specific identity."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.kms_key_iam_member_public
import rego.v1

deny contains res if {
	input.type == "google_kms_crypto_key_iam_member"
	vals := [v |
		c1 := input.attributes["member"]
		v := c1
		v != null
	]
	some v in vals
	v in {"allUsers", "allAuthenticatedUsers"}
	res := {"msg": sprintf("%s: %s", [input.address, "KMS key IAM member grants access to everyone"])}
}
