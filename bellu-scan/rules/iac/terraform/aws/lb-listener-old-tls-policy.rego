# METADATA
# title: "Load balancer listener uses an outdated TLS policy"
# custom:
#   id: iac.aws.lb-listener-old-tls-policy
#   severity: high
#   description: "Load balancer listener uses an outdated TLS policy. Old protocol versions have known weaknesses."
#   resolution: "Use a TLS 1.2 or newer policy."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.lb_listener_old_tls_policy
import rego.v1

deny contains res if {
	input.type in {"aws_lb_listener", "aws_alb_listener"}
	vals := [v |
		c1 := input.attributes["ssl_policy"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	regex.match(`^ELBSecurityPolicy-(2015|2016|TLS-1-0|TLS-1-1)`, v)
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer listener uses an outdated TLS policy"])}
}
