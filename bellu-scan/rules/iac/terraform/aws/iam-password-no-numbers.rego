# METADATA
# title: "Password policy does not require numbers"
# custom:
#   id: iac.aws.iam-password-no-numbers
#   severity: low
#   description: "Password policy does not require numbers. Simple passwords are easier to guess."
#   resolution: "Set require_numbers = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.iam_password_no_numbers
import rego.v1

deny contains res if {
	input.type == "aws_iam_account_password_policy"
	vals := [v |
		c1 := input.attributes["require_numbers"]
		v := c1
		v != null
	]
	not input.unknown_keys["require_numbers"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Password policy does not require numbers"])}
}

deny contains res if {
	input.type == "aws_iam_account_password_policy"
	vals := [v |
		c1 := input.attributes["require_numbers"]
		v := c1
		v != null
	]
	not input.unknown_keys["require_numbers"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Password policy does not require numbers"])}
}
