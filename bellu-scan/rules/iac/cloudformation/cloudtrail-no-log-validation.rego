# METADATA
# title: "CloudTrail log file validation is off"
# custom:
#   id: iac.cfn.cloudtrail-no-log-validation
#   severity: medium
#   description: "CloudTrail log file validation is off. Tampering with delivered logs cannot be detected."
#   resolution: "Set EnableLogFileValidation to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["CIS:AWS-3.2", "NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.cloudtrail_no_log_validation
import rego.v1

deny contains res if {
	input.type == "AWS::CloudTrail::Trail"
	vals := [v |
		c1 := input.attributes["EnableLogFileValidation"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableLogFileValidation"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail log file validation is off"])}
}

deny contains res if {
	input.type == "AWS::CloudTrail::Trail"
	vals := [v |
		c1 := input.attributes["EnableLogFileValidation"]
		v := c1
		v != null
	]
	not input.unknown_keys["EnableLogFileValidation"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail log file validation is off"])}
}
