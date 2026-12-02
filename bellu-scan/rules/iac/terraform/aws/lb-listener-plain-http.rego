# METADATA
# title: "Load balancer listener uses plain HTTP"
# custom:
#   id: iac.aws.lb-listener-plain-http
#   severity: high
#   description: "Load balancer listener uses plain HTTP. Traffic is not encrypted and can be read or changed."
#   resolution: "Redirect HTTP to HTTPS or use an HTTPS listener."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.lb_listener_plain_http
import rego.v1

deny contains res if {
	input.type in {"aws_lb_listener", "aws_alb_listener"}
	input.attributes.protocol == "HTTP"
	not any_redirect
	res := {"msg": sprintf("%s: listener uses plain HTTP without a redirect", [input.address])}
}

any_redirect if {
	some a in input.attributes.default_action
	a.type == "redirect"
}
