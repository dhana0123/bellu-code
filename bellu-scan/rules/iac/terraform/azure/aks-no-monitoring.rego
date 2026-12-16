# METADATA
# title: "AKS has no monitoring agent"
# custom:
#   id: iac.azure.aks-no-monitoring
#   severity: low
#   description: "AKS has no monitoring agent. Cluster health and logs are not collected."
#   resolution: "Add oms_agent."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.azure.aks_no_monitoring
import rego.v1

deny contains res if {
	input.type == "azurerm_kubernetes_cluster"
	vals := [v |
		c1 := input.attributes["oms_agent"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["oms_agent"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "AKS has no monitoring agent"])}
}
