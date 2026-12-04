# METADATA
# title: "AKS API server has no authorized IP ranges"
# custom:
#   id: iac.azure.aks-no-authorized-ranges
#   severity: medium
#   description: "AKS API server has no authorized IP ranges. Any address can reach the API server."
#   resolution: "Set api_server_access_profile.authorized_ip_ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.6"]
package bellu.iac.azure.aks_no_authorized_ranges
import rego.v1

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["api_server_access_profile"]
		is_array(c1)
		some e2 in c1
		c3 := e2["authorized_ip_ranges"]
		v := c3
		v != null
	]
	not input.unknown_keys["api_server_access_profile"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "AKS API server has no authorized IP ranges"])}
}
