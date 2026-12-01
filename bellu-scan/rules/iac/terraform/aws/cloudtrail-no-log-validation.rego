# METADATA
# title: "CloudTrail log file validation is off"
# custom:
#   id: iac.aws.cloudtrail-no-log-validation
#   severity: medium
#   description: "CloudTrail log file validation is off. Tampered logs cannot be detected."
#   resolution: "Set enable_log_file_validation = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.cloudtrail_no_log_validation
import rego.v1

deny contains res if {
	input.type == "aws_cloudtrail"
	vals := [v |
		c1 := input.attributes["enable_log_file_validation"]
		v := c1
		v != null
	]
	not input.unknown_keys["enable_log_file_validation"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail log file validation is off"])}
}

deny contains res if {
	input.type == "aws_cloudtrail"
	vals := [v |
		c1 := input.attributes["enable_log_file_validation"]
		v := c1
		v != null
	]
	not input.unknown_keys["enable_log_file_validation"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail log file validation is off"])}
}
