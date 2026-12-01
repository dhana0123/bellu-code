# METADATA
# title: "Log Analytics keeps logs under 90 days"
# custom:
#   id: iac.azure.loganalytics-short-retention
#   severity: low
#   description: "Log Analytics keeps logs under 90 days. Short retention limits investigations."
#   resolution: "Set retention_in_days to 90 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.loganalytics_short_retention
import rego.v1

deny contains res if {
	input.type == "azurerm_log_analytics_workspace"
	vals := [v |
		c1 := input.attributes["retention_in_days"]
		v := c1
		v != null
	]
	some v in vals
	is_number(v)
	v < 90
	res := {"msg": sprintf("%s: %s", [input.address, "Log Analytics keeps logs under 90 days"])}
}
