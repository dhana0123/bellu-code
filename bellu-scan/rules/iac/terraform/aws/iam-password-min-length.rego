# METADATA
# title: "Password policy minimum length is below 14"
# custom:
#   id: iac.aws.iam-password-min-length
#   severity: medium
#   description: "Password policy minimum length is below 14. Short passwords are easier to guess."
#   resolution: "Set minimum_password_length to 14 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.iam_password_min_length
import rego.v1

deny contains res if {
	input.type == "aws_iam_account_password_policy"
	vals := [v |
		c1 := input.attributes["minimum_password_length"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 14
	res := {"msg": sprintf("%s: %s", [input.address, "Password policy minimum length is below 14"])}
}
