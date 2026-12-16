# METADATA
# title: "Log group does not use a customer managed key"
# custom:
#   id: iac.aws.cloudwatch-log-group-no-cmk
#   severity: low
#   description: "Log group does not use a customer managed key. Logs use a service key."
#   resolution: "Set kms_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:10.2", "PCI-DSS:3.5", "SOC2:CC6.1", "SOC2:CC7.2"]
package bellu.iac.aws.cloudwatch_log_group_no_cmk
import rego.v1

deny contains res if {
	input.type == "aws_cloudwatch_log_group"
	vals := [v |
		c1 := input.attributes["kms_key_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["kms_key_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Log group does not use a customer managed key"])}
}
