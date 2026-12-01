# METADATA
# title: "Activity log profile keeps logs under a year"
# custom:
#   id: iac.azure.monitor-log-profile-short-retention
#   severity: low
#   description: "Activity log profile keeps logs under a year. Short retention limits investigations."
#   resolution: "Set retention_policy.days to 365 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.monitor_log_profile_short_retention
import rego.v1

deny contains res if {
	input.type == "azurerm_monitor_log_profile"
	vals := [v |
		c1 := input.attributes["retention_policy"]
		is_array(c1)
		some e2 in c1
		c3 := e2["days"]
		v := c3
		v != null
	]
	some v in vals
	is_number(v)
	v < 365
	res := {"msg": sprintf("%s: %s", [input.address, "Activity log profile keeps logs under a year"])}
}
