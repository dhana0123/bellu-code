# METADATA
# title: "Key Vault has no network rules"
# custom:
#   id: iac.azure.keyvault-no-network-acls
#   severity: low
#   description: "Key Vault has no network rules. Traffic from any network is accepted."
#   resolution: "Add network_acls."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.azure.keyvault_no_network_acls
import rego.v1

deny contains res if {
	input.type == "azurerm_key_vault"
	vals := [v |
		c1 := input.attributes["network_acls"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["network_acls"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Key Vault has no network rules"])}
}
