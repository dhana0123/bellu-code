# METADATA
# title: "Password policy allows quick reuse"
# custom:
#   id: iac.aws.iam-password-reuse-allowed
#   severity: low
#   description: "Password policy allows quick reuse. Reused passwords weaken rotation."
#   resolution: "Set password_reuse_prevention to 24."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.iam_password_reuse_allowed
import rego.v1

deny contains res if {
	input.type == "aws_iam_account_password_policy"
	vals := [v |
		c1 := input.attributes["password_reuse_prevention"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 24
	res := {"msg": sprintf("%s: %s", [input.address, "Password policy allows quick reuse"])}
}
