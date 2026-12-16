# METADATA
# title: "Load balancer forwards invalid HTTP headers"
# custom:
#   id: iac.aws.lb-keeps-invalid-headers
#   severity: medium
#   description: "Load balancer forwards invalid HTTP headers. Malformed headers can enable request smuggling."
#   resolution: "Set drop_invalid_header_fields = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.lb_keeps_invalid_headers
import rego.v1

deny contains res if {
	input.type in {"aws_lb", "aws_alb"}
	vals := [v |
		c1 := input.attributes["drop_invalid_header_fields"]
		v := c1
		v != null
	]
	not input.unknown_keys["drop_invalid_header_fields"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer forwards invalid HTTP headers"])}
}

deny contains res if {
	input.type in {"aws_lb", "aws_alb"}
	vals := [v |
		c1 := input.attributes["drop_invalid_header_fields"]
		v := c1
		v != null
	]
	not input.unknown_keys["drop_invalid_header_fields"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer forwards invalid HTTP headers"])}
}
