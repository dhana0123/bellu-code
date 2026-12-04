# METADATA
# title: "KMS key deletion window is short"
# custom:
#   id: iac.aws.kms-short-deletion-window
#   severity: low
#   description: "KMS key deletion window is short. A short window leaves little time to undo a mistake."
#   resolution: "Set deletion_window_in_days to 14 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.kms_short_deletion_window
import rego.v1

deny contains res if {
	input.type == "aws_kms_key"
	vals := [v |
		c1 := input.attributes["deletion_window_in_days"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 14
	res := {"msg": sprintf("%s: %s", [input.address, "KMS key deletion window is short"])}
}
