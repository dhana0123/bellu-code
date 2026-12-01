# METADATA
# title: "Key Vault secret has no expiry date"
# custom:
#   id: iac.azure.keyvault-secret-no-expiry
#   severity: low
#   description: "Key Vault secret has no expiry date. Secrets without expiry are never rotated."
#   resolution: "Set expiration_date."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.keyvault_secret_no_expiry
import rego.v1

deny contains res if {
	input.type == "azurerm_key_vault_secret"
	vals := [v |
		c1 := input.attributes["expiration_date"]
		v := c1
		v != null
	]
	not input.unknown_keys["expiration_date"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Key Vault secret has no expiry date"])}
}
