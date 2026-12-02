# METADATA
# title: "CloudFront has no web ACL"
# custom:
#   id: iac.aws.cloudfront-no-waf
#   severity: low
#   description: "CloudFront has no web ACL. Requests are not filtered by a WAF."
#   resolution: "Set web_acl_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.aws.cloudfront_no_waf
import rego.v1

deny contains res if {
	input.type == "aws_cloudfront_distribution"
	vals := [v |
		c1 := input.attributes["web_acl_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["web_acl_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront has no web ACL"])}
}
