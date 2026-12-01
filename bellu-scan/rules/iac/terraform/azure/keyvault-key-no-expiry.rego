# METADATA
# title: "Key Vault key has no expiry date"
# custom:
#   id: iac.azure.keyvault-key-no-expiry
#   severity: low
#   description: "Key Vault key has no expiry date. Keys without expiry are never rotated."
#   resolution: "Set expiration_date."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.keyvault_key_no_expiry
import rego.v1

deny contains res if {
	input.type == "azurerm_key_vault_key"
	vals := [v |
		c1 := input.attributes["expiration_date"]
		v := c1
		v != null
	]
	not input.unknown_keys["expiration_date"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Key Vault key has no expiry date"])}
}
