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
