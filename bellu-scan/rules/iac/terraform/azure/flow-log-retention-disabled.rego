# METADATA
# title: "Flow log retention is disabled"
# custom:
#   id: iac.azure.flow-log-retention-disabled
#   severity: low
#   description: "Flow log retention is disabled. Logs are kept forever or deleted without policy."
#   resolution: "Set retention_policy.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:10.2", "PCI-DSS:2.2", "SOC2:CC7.1", "SOC2:CC7.2"]
package bellu.iac.azure.flow_log_retention_disabled
import rego.v1

deny contains res if {
	input.type == "azurerm_network_watcher_flow_log"
	vals := [v |
		c1 := input.attributes["retention_policy"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["retention_policy"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Flow log retention is disabled"])}
}

deny contains res if {
	input.type == "azurerm_network_watcher_flow_log"
	vals := [v |
		c1 := input.attributes["retention_policy"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["retention_policy"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Flow log retention is disabled"])}
}
