# METADATA
# title: "Cosmos DB has no customer managed key"
# custom:
#   id: iac.azure.cosmosdb-no-cmk
#   severity: low
#   description: "Cosmos DB has no customer managed key. Data uses a platform key."
#   resolution: "Set key_vault_key_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.cosmosdb_no_cmk
import rego.v1

deny contains res if {
	input.type == "azurerm_cosmosdb_account"
	vals := [v |
		c1 := input.attributes["key_vault_key_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["key_vault_key_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Cosmos DB has no customer managed key"])}
}
