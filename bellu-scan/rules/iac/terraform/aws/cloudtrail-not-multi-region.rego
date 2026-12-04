# METADATA
# title: "CloudTrail does not cover all regions"
# custom:
#   id: iac.aws.cloudtrail-not-multi-region
#   severity: medium
#   description: "CloudTrail does not cover all regions. Activity in other regions goes unrecorded."
#   resolution: "Set is_multi_region_trail = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-3.1"]
package bellu.iac.aws.cloudtrail_not_multi_region
import rego.v1

deny contains res if {
	input.type == "aws_cloudtrail"
	vals := [v |
		c1 := input.attributes["is_multi_region_trail"]
		v := c1
		v != null
	]
	not input.unknown_keys["is_multi_region_trail"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail does not cover all regions"])}
}

deny contains res if {
	input.type == "aws_cloudtrail"
	vals := [v |
		c1 := input.attributes["is_multi_region_trail"]
		v := c1
		v != null
	]
	not input.unknown_keys["is_multi_region_trail"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail does not cover all regions"])}
}
