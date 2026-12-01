# METADATA
# title: "AKS has no network policy"
# custom:
#   id: iac.azure.aks-no-network-policy
#   severity: medium
#   description: "AKS has no network policy. Pods can talk to every other pod."
#   resolution: "Set network_profile.network_policy."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.aks_no_network_policy
import rego.v1

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["network_profile"]
		is_array(c1)
		some e2 in c1
		c3 := e2["network_policy"]
		v := c3
		v != null
	]
	not input.unknown_keys["network_profile"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "AKS has no network policy"])}
}
