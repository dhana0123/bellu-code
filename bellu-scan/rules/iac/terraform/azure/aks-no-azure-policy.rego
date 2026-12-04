# METADATA
# title: "AKS has no Azure Policy add-on"
# custom:
#   id: iac.azure.aks-no-azure-policy
#   severity: low
#   description: "AKS has no Azure Policy add-on. Admission policies cannot be enforced."
#   resolution: "Set azure_policy_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.azure.aks_no_azure_policy
import rego.v1

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["azure_policy_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["azure_policy_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "AKS has no Azure Policy add-on"])}
}

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["azure_policy_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["azure_policy_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "AKS has no Azure Policy add-on"])}
}
