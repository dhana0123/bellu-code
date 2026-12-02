# METADATA
# title: "AKS Kubernetes RBAC is off"
# custom:
#   id: iac.azure.aks-no-rbac
#   severity: high
#   description: "AKS Kubernetes RBAC is off. Every user has full cluster access."
#   resolution: "Set role_based_access_control_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.azure.aks_no_rbac
import rego.v1

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["role_based_access_control_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "AKS Kubernetes RBAC is off"])}
}
