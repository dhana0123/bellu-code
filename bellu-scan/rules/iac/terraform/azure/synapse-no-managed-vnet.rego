# METADATA
# title: "Synapse workspace has no managed virtual network"
# custom:
#   id: iac.azure.synapse-no-managed-vnet
#   severity: low
#   description: "Synapse workspace has no managed virtual network. Outbound traffic is not restricted."
#   resolution: "Set managed_virtual_network_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.azure.synapse_no_managed_vnet
import rego.v1

deny contains res if {
	input.type == "azurerm_synapse_workspace"
	vals := [v |
		c1 := input.attributes["managed_virtual_network_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["managed_virtual_network_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Synapse workspace has no managed virtual network"])}
}

deny contains res if {
	input.type == "azurerm_synapse_workspace"
	vals := [v |
		c1 := input.attributes["managed_virtual_network_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["managed_virtual_network_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Synapse workspace has no managed virtual network"])}
}
