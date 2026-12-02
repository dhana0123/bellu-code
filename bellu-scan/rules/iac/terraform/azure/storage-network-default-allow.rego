# METADATA
# title: "Storage account network rules allow by default"
# custom:
#   id: iac.azure.storage-network-default-allow
#   severity: high
#   description: "Storage account network rules allow by default. Traffic from any network is accepted."
#   resolution: "Set network_rules.default_action = Deny."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.azure.storage_network_default_allow
import rego.v1

deny contains res if {
	input.type == "azurerm_storage_account"
	vals := [v |
		c1 := input.attributes["network_rules"]
		is_array(c1)
		some e2 in c1
		c3 := e2["default_action"]
		v := c3
		v != null
	]
	some v in vals
	v in {"Allow"}
	res := {"msg": sprintf("%s: %s", [input.address, "Storage account network rules allow by default"])}
}
