# METADATA
# title: "Load balancer listener uses an outdated TLS policy"
# custom:
#   id: iac.cfn.elbv2-listener-old-tls-policy
#   severity: high
#   description: "Load balancer listener uses an outdated TLS policy. Old policies allow TLS 1.0 and 1.1."
#   resolution: "Use a TLS 1.2 or TLS 1.3 policy."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.cfn.elbv2_listener_old_tls_policy
import rego.v1

deny contains res if {
	input.type == "AWS::ElasticLoadBalancingV2::Listener"
	vals := [v |
		c1 := input.attributes["SslPolicy"]
		v := c1
		v != null
	]
	some v in vals
	v in {"ELBSecurityPolicy-2016-08", "ELBSecurityPolicy-TLS-1-0-2015-04", "ELBSecurityPolicy-TLS-1-1-2017-01"}
	res := {"msg": sprintf("%s: %s", [input.address, "Load balancer listener uses an outdated TLS policy"])}
}
