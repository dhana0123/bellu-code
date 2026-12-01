# METADATA
# title: "Load balancer listener uses plain HTTP"
# custom:
#   id: iac.cfn.elbv2-listener-plain-http
#   severity: medium
#   description: "Load balancer listener uses plain HTTP. Traffic is sent without encryption."
#   resolution: "Use HTTPS, or redirect HTTP to HTTPS."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.elbv2_listener_plain_http
import rego.v1

deny contains res if {
	input.type == "AWS::ElasticLoadBalancingV2::Listener"
	input.attributes.Protocol == "HTTP"
	not redirects
	res := {"msg": sprintf("%s: listener uses plain HTTP", [input.address])}
}

redirects if {
	some a in input.attributes.DefaultActions
	a.Type == "redirect"
}
