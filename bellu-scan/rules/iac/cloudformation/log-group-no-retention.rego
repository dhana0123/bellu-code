# METADATA
# title: "CloudWatch log group has no retention period"
# custom:
#   id: iac.cfn.log-group-no-retention
#   severity: low
#   description: "CloudWatch log group has no retention period. Logs are kept forever, which raises cost and exposure."
#   resolution: "Set RetentionInDays."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.log_group_no_retention
import rego.v1

deny contains res if {
	input.type == "AWS::Logs::LogGroup"
	vals := [v |
		c1 := input.attributes["RetentionInDays"]
		v := c1
		v != null
	]
	not input.unknown_keys["RetentionInDays"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudWatch log group has no retention period"])}
}
