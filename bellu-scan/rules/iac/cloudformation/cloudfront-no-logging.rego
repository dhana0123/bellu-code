# METADATA
# title: "CloudFront distribution has no access logging"
# custom:
#   id: iac.cfn.cloudfront-no-logging
#   severity: low
#   description: "CloudFront distribution has no access logging. Requests cannot be audited."
#   resolution: "Add a Logging block."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.cloudfront_no_logging
import rego.v1

deny contains res if {
	input.type == "AWS::CloudFront::Distribution"
	vals := [v |
		c1 := input.attributes["DistributionConfig"]
		c2 := c1["Logging"]
		v := c2
		v != null
	]
	not input.unknown_keys["DistributionConfig"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront distribution has no access logging"])}
}
