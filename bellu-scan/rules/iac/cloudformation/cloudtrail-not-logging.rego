# METADATA
# title: "CloudTrail trail is not logging"
# custom:
#   id: iac.cfn.cloudtrail-not-logging
#   severity: high
#   description: "CloudTrail trail is not logging. A stopped trail records no API activity."
#   resolution: "Set IsLogging to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.cloudtrail_not_logging
import rego.v1

deny contains res if {
	input.type == "AWS::CloudTrail::Trail"
	vals := [v |
		c1 := input.attributes["IsLogging"]
		v := c1
		v != null
	]
	not input.unknown_keys["IsLogging"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail trail is not logging"])}
}

deny contains res if {
	input.type == "AWS::CloudTrail::Trail"
	vals := [v |
		c1 := input.attributes["IsLogging"]
		v := c1
		v != null
	]
	not input.unknown_keys["IsLogging"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail trail is not logging"])}
}
