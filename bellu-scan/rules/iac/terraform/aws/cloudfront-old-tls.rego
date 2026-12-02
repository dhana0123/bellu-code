# METADATA
# title: "CloudFront allows TLS older than 1.2"
# custom:
#   id: iac.aws.cloudfront-old-tls
#   severity: medium
#   description: "CloudFront allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set minimum_protocol_version to TLSv1.2_2021."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.cloudfront_old_tls
import rego.v1

deny contains res if {
	input.type == "aws_cloudfront_distribution"
	vals := [v |
		c1 := input.attributes["viewer_certificate"]
		is_array(c1)
		some e2 in c1
		c3 := e2["minimum_protocol_version"]
		v := c3
		v != null
	]
	not input.unknown_keys["viewer_certificate"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront allows TLS older than 1.2"])}
}

deny contains res if {
	input.type == "aws_cloudfront_distribution"
	vals := [v |
		c1 := input.attributes["viewer_certificate"]
		is_array(c1)
		some e2 in c1
		c3 := e2["minimum_protocol_version"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"TLSv1.2_2018", "TLSv1.2_2019", "TLSv1.2_2021"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudFront allows TLS older than 1.2"])}
}
