# METADATA
# title: "EC2 detailed monitoring is off"
# custom:
#   id: iac.aws.ec2-no-detailed-monitoring
#   severity: low
#   description: "EC2 detailed monitoring is off. Basic monitoring has five-minute granularity."
#   resolution: "Set monitoring = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.ec2_no_detailed_monitoring
import rego.v1

deny contains res if {
	input.type == "aws_instance"
	vals := [v |
		c1 := input.attributes["monitoring"]
		v := c1
		v != null
	]
	not input.unknown_keys["monitoring"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EC2 detailed monitoring is off"])}
}

deny contains res if {
	input.type == "aws_instance"
	vals := [v |
		c1 := input.attributes["monitoring"]
		v := c1
		v != null
	]
	not input.unknown_keys["monitoring"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "EC2 detailed monitoring is off"])}
}
