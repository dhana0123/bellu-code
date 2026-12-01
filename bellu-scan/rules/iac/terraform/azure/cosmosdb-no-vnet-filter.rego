# METADATA
# title: "Cosmos DB has no virtual network filter"
# custom:
#   id: iac.azure.cosmosdb-no-vnet-filter
#   severity: medium
#   description: "Cosmos DB has no virtual network filter. Any network can connect."
#   resolution: "Set is_virtual_network_filter_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.cosmosdb_no_vnet_filter
import rego.v1

deny contains res if {
	input.type == "azurerm_cosmosdb_account"
	vals := [v |
		c1 := input.attributes["is_virtual_network_filter_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["is_virtual_network_filter_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Cosmos DB has no virtual network filter"])}
}

deny contains res if {
	input.type == "azurerm_cosmosdb_account"
	vals := [v |
		c1 := input.attributes["is_virtual_network_filter_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["is_virtual_network_filter_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cosmos DB has no virtual network filter"])}
}
