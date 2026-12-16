# METADATA
# title: "CloudTrail skips global service events"
# custom:
#   id: iac.aws.cloudtrail-no-global-events
#   severity: low
#   description: "CloudTrail skips global service events. IAM activity is not recorded."
#   resolution: "Set include_global_service_events = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.cloudtrail_no_global_events
import rego.v1

deny contains res if {
	input.type == "aws_cloudtrail"
	vals := [v |
		c1 := input.attributes["include_global_service_events"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "CloudTrail skips global service events"])}
}
