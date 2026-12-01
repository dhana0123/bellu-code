# METADATA
# title: "Load balancer is internet facing"
# custom:
#   id: iac.aws.lb-internet-facing
#   severity: low
#   description: "Load balancer is internet facing. The load balancer accepts traffic from the internet."
#   resolution: "Set internal = true unless the service must be public."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.lb_internet_facing
import rego.v1

deny contains res if {
	input.type in {"aws_lb", "aws_alb"}
	vals := [v |
		c1 := input.attributes["internal"]
		v := c1
		v != null
	]
	not input.unknown_keys["internal"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer is internet facing"])}
}

deny contains res if {
	input.type in {"aws_lb", "aws_alb"}
	vals := [v |
		c1 := input.attributes["internal"]
		v := c1
		v != null
	]
	not input.unknown_keys["internal"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer is internet facing"])}
}
