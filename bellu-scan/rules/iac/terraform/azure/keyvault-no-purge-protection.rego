# METADATA
# title: "Key Vault has no purge protection"
# custom:
#   id: iac.azure.keyvault-no-purge-protection
#   severity: medium
#   description: "Key Vault has no purge protection. Deleted keys and secrets can be purged."
#   resolution: "Set purge_protection_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.azure.keyvault_no_purge_protection
import rego.v1

deny contains res if {
	input.type == "azurerm_key_vault"
	vals := [v |
		c1 := input.attributes["purge_protection_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["purge_protection_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Key Vault has no purge protection"])}
}

deny contains res if {
	input.type == "azurerm_key_vault"
	vals := [v |
		c1 := input.attributes["purge_protection_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["purge_protection_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Key Vault has no purge protection"])}
}
