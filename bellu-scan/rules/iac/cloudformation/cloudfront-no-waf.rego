# METADATA
# title: "CloudFront distribution has no web ACL"
# custom:
#   id: iac.cfn.cloudfront-no-waf
#   severity: low
#   description: "CloudFront distribution has no web ACL. Requests are not filtered by a WAF."
#   resolution: "Set WebACLId."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.cloudfront_no_waf
import rego.v1

deny contains res if {
	input.type == "AWS::CloudFront::Distribution"
	vals := [v |
		c1 := input.attributes["DistributionConfig"]
		c2 := c1["WebACLId"]
		v := c2
		v != null
	]
	not input.unknown_keys["DistributionConfig"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront distribution has no web ACL"])}
}
