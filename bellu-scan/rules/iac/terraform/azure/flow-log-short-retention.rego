# METADATA
# title: "Flow logs are kept under 90 days"
# custom:
#   id: iac.azure.flow-log-short-retention
#   severity: low
#   description: "Flow logs are kept under 90 days. Short retention limits investigations."
#   resolution: "Set retention_policy.days to 90 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.flow_log_short_retention
import rego.v1

deny contains res if {
	input.type == "azurerm_network_watcher_flow_log"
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
	v < 90
	res := {"msg": sprintf("%s: %s", [input.address, "Flow logs are kept under 90 days"])}
}
