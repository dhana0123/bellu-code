# METADATA
# title: "Cosmos DB allows key authentication"
# custom:
#   id: iac.azure.cosmosdb-key-auth
#   severity: low
#   description: "Cosmos DB allows key authentication. Account keys are long-lived shared secrets."
#   resolution: "Set local_authentication_disabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.cosmosdb_key_auth
import rego.v1

deny contains res if {
	input.type == "azurerm_cosmosdb_account"
	vals := [v |
		c1 := input.attributes["local_authentication_disabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["local_authentication_disabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Cosmos DB allows key authentication"])}
}

deny contains res if {
	input.type == "azurerm_cosmosdb_account"
	vals := [v |
		c1 := input.attributes["local_authentication_disabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["local_authentication_disabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cosmos DB allows key authentication"])}
}
