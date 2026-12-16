# METADATA
# title: "Classic load balancer listener uses HTTP"
# custom:
#   id: iac.aws.elb-listener-plain-http
#   severity: medium
#   description: "Classic load balancer listener uses HTTP. Traffic is not encrypted."
#   resolution: "Use an HTTPS or SSL listener."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.elb_listener_plain_http
import rego.v1

deny contains res if {
	input.type == "aws_elb"
	vals := [v |
		c1 := input.attributes["listener"]
		is_array(c1)
		some e2 in c1
		c3 := e2["lb_protocol"]
		v := c3
		v != null
	]
	some v in vals
	v in {"http"}
	res := {"msg": sprintf("%s: %s", [input.address, "Classic load balancer listener uses HTTP"])}
}
