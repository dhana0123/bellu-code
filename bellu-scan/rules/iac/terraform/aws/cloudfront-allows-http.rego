# METADATA
# title: "CloudFront allows plain HTTP"
# custom:
#   id: iac.aws.cloudfront-allows-http
#   severity: high
#   description: "CloudFront allows plain HTTP. Viewers can fetch content without TLS."
#   resolution: "Set viewer_protocol_policy to redirect-to-https or https-only."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.cloudfront_allows_http
import rego.v1

deny contains res if {
	input.type == "aws_cloudfront_distribution"
	vals := [v |
		c1 := input.attributes["default_cache_behavior"]
		is_array(c1)
		some e2 in c1
		c3 := e2["viewer_protocol_policy"]
		v := c3
		v != null
	]
	some v in vals
	v in {"allow-all"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront allows plain HTTP"])}
}
