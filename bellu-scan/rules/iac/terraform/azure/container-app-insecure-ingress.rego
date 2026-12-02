# METADATA
# title: "Container app allows insecure ingress"
# custom:
#   id: iac.azure.container-app-insecure-ingress
#   severity: medium
#   description: "Container app allows insecure ingress. Requests can be sent without TLS."
#   resolution: "Set ingress.allow_insecure_connections = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-13", "NIST-800-53:SC-7", "NIST-800-53:SC-8", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:4.2", "SOC2:CC6.6", "SOC2:CC6.7"]
package bellu.iac.azure.container_app_insecure_ingress
import rego.v1

deny contains res if {
	input.type == "azurerm_container_app"
	vals := [v |
		c1 := input.attributes["ingress"]
		is_array(c1)
		some e2 in c1
		c3 := e2["allow_insecure_connections"]
		v := c3
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Container app allows insecure ingress"])}
}
