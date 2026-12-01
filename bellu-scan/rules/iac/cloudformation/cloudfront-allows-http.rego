# METADATA
# title: "CloudFront distribution serves viewers over plain HTTP"
# custom:
#   id: iac.cfn.cloudfront-allows-http
#   severity: medium
#   description: "CloudFront distribution serves viewers over plain HTTP. Viewers can fetch content without encryption."
#   resolution: "Set ViewerProtocolPolicy to redirect-to-https or https-only."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.cloudfront_allows_http
import rego.v1

deny contains res if {
	input.type == "AWS::CloudFront::Distribution"
	vals := [v |
		c1 := input.attributes["DistributionConfig"]
		c2 := c1["DefaultCacheBehavior"]
		c3 := c2["ViewerProtocolPolicy"]
		v := c3
		v != null
	]
	some v in vals
	v in {"allow-all"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront distribution serves viewers over plain HTTP"])}
}
