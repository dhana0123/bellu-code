# METADATA
# title: "WAF web ACL does not sample requests"
# custom:
#   id: iac.aws.wafv2-no-sampled-requests
#   severity: low
#   description: "WAF web ACL does not sample requests. Rule matches cannot be inspected."
#   resolution: "Set sampled_requests_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:10.2", "PCI-DSS:2.2", "SOC2:CC7.1", "SOC2:CC7.2"]
package bellu.iac.aws.wafv2_no_sampled_requests
import rego.v1

deny contains res if {
	input.type == "aws_wafv2_web_acl"
	vals := [v |
		c1 := input.attributes["visibility_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["sampled_requests_enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["visibility_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "WAF web ACL does not sample requests"])}
}

deny contains res if {
	input.type == "aws_wafv2_web_acl"
	vals := [v |
		c1 := input.attributes["visibility_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["sampled_requests_enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["visibility_config"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "WAF web ACL does not sample requests"])}
}
