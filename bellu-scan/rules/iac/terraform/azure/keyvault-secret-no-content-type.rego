# METADATA
# title: "Key Vault secret has no content type"
# custom:
#   id: iac.azure.keyvault-secret-no-content-type
#   severity: info
#   description: "Key Vault secret has no content type. A content type tells consumers how to use the value."
#   resolution: "Set content_type."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.keyvault_secret_no_content_type
import rego.v1

deny contains res if {
	input.type == "azurerm_key_vault_secret"
	vals := [v |
		c1 := input.attributes["content_type"]
		v := c1
		v != null
	]
	not input.unknown_keys["content_type"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Key Vault secret has no content type"])}
}
