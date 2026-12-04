# METADATA
# title: "Password policy allows passwords older than 90 days"
# custom:
#   id: iac.aws.iam-password-long-lifetime
#   severity: low
#   description: "Password policy allows passwords older than 90 days. Old passwords have had more time to leak."
#   resolution: "Set max_password_age to 90 or less."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.iam_password_long_lifetime
import rego.v1

deny contains res if {
	input.type == "aws_iam_account_password_policy"
	vals := [v |
		c1 := input.attributes["max_password_age"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v > 90
	res := {"msg": sprintf("%s: %s", [input.address, "Password policy allows passwords older than 90 days"])}
}
