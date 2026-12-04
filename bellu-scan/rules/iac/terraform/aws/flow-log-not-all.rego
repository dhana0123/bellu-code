# METADATA
# title: "VPC flow log does not capture all traffic"
# custom:
#   id: iac.aws.flow-log-not-all
#   severity: low
#   description: "VPC flow log does not capture all traffic. Accepted-only or rejected-only logs hide part of the traffic."
#   resolution: "Set traffic_type = ALL."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-3.9", "NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.flow_log_not_all
import rego.v1

deny contains res if {
	input.type == "aws_flow_log"
	vals := [v |
		c1 := input.attributes["traffic_type"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"ALL"}
	res := {"msg": sprintf("%s: %s", [input.address, "VPC flow log does not capture all traffic"])}
}
