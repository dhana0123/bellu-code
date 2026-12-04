# METADATA
# title: "Log group has no retention period"
# custom:
#   id: iac.aws.cloudwatch-log-group-no-retention
#   severity: low
#   description: "Log group has no retention period. Logs are kept forever or removed ad hoc."
#   resolution: "Set retention_in_days."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.cloudwatch_log_group_no_retention
import rego.v1

deny contains res if {
	input.type == "aws_cloudwatch_log_group"
	vals := [v |
		c1 := input.attributes["retention_in_days"]
		v := c1
		v != null
	]
	not input.unknown_keys["retention_in_days"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Log group has no retention period"])}
}
