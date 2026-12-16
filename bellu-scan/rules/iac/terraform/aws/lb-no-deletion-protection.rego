# METADATA
# title: "Load balancer has no deletion protection"
# custom:
#   id: iac.aws.lb-no-deletion-protection
#   severity: low
#   description: "Load balancer has no deletion protection. The load balancer can be deleted by one API call."
#   resolution: "Set enable_deletion_protection = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.aws.lb_no_deletion_protection
import rego.v1

deny contains res if {
	input.type in {"aws_lb", "aws_alb"}
	vals := [v |
		c1 := input.attributes["enable_deletion_protection"]
		v := c1
		v != null
	]
	not input.unknown_keys["enable_deletion_protection"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer has no deletion protection"])}
}

deny contains res if {
	input.type in {"aws_lb", "aws_alb"}
	vals := [v |
		c1 := input.attributes["enable_deletion_protection"]
		v := c1
		v != null
	]
	not input.unknown_keys["enable_deletion_protection"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer has no deletion protection"])}
}
