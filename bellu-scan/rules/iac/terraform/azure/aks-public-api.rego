# METADATA
# title: "AKS API server is public"
# custom:
#   id: iac.azure.aks-public-api
#   severity: medium
#   description: "AKS API server is public. The API server is reachable from the internet."
#   resolution: "Set private_cluster_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.aks_public_api
import rego.v1

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["private_cluster_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["private_cluster_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "AKS API server is public"])}
}

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["private_cluster_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["private_cluster_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "AKS API server is public"])}
}
