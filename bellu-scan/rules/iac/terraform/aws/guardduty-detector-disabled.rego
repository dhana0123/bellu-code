# METADATA
# title: "GuardDuty detector is disabled"
# custom:
#   id: iac.aws.guardduty-detector-disabled
#   severity: medium
#   description: "GuardDuty detector is disabled. Threat detection is off."
#   resolution: "Set enable = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.guardduty_detector_disabled
import rego.v1

deny contains res if {
	input.type == "aws_guardduty_detector"
	vals := [v |
		c1 := input.attributes["enable"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "GuardDuty detector is disabled"])}
}
