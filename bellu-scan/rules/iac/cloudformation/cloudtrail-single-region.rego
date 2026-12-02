# METADATA
# title: "CloudTrail trail does not cover all regions"
# custom:
#   id: iac.cfn.cloudtrail-single-region
#   severity: medium
#   description: "CloudTrail trail does not cover all regions. Activity in other regions is not recorded."
#   resolution: "Set IsMultiRegionTrail to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-3.1"]
package bellu.iac.cfn.cloudtrail_single_region
import rego.v1

deny contains res if {
	input.type == "AWS::CloudTrail::Trail"
	vals := [v |
		c1 := input.attributes["IsMultiRegionTrail"]
		v := c1
		v != null
	]
	not input.unknown_keys["IsMultiRegionTrail"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail trail does not cover all regions"])}
}

deny contains res if {
	input.type == "AWS::CloudTrail::Trail"
	vals := [v |
		c1 := input.attributes["IsMultiRegionTrail"]
		v := c1
		v != null
	]
	not input.unknown_keys["IsMultiRegionTrail"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail trail does not cover all regions"])}
}
