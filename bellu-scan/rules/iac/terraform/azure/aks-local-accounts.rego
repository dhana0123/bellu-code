# METADATA
# title: "AKS allows local accounts"
# custom:
#   id: iac.azure.aks-local-accounts
#   severity: low
#   description: "AKS allows local accounts. Local admin credentials bypass Azure AD."
#   resolution: "Set local_account_disabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.azure.aks_local_accounts
import rego.v1

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["local_account_disabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["local_account_disabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "AKS allows local accounts"])}
}

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["local_account_disabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["local_account_disabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "AKS allows local accounts"])}
}
