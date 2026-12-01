# METADATA
# title: "CloudFront distribution allows old TLS versions"
# custom:
#   id: iac.cfn.cloudfront-old-tls
#   severity: high
#   description: "CloudFront distribution allows old TLS versions. TLS 1.0 and 1.1 are deprecated."
#   resolution: "Set MinimumProtocolVersion to TLSv1.2_2021 or newer."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.cloudfront_old_tls
import rego.v1

deny contains res if {
	input.type == "AWS::CloudFront::Distribution"
	vals := [v |
		c1 := input.attributes["DistributionConfig"]
		c2 := c1["ViewerCertificate"]
		c3 := c2["MinimumProtocolVersion"]
		v := c3
		v != null
	]
	some v in vals
	v in {"TLSv1", "TLSv1_2016", "TLSv1.1_2016"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront distribution allows old TLS versions"])}
}
