# METADATA
# title: "Network interface forwards IP traffic"
# custom:
#   id: iac.azure.nic-ip-forwarding
#   severity: low
#   description: "Network interface forwards IP traffic. The VM can route traffic between networks."
#   resolution: "Set ip_forwarding_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.azure.nic_ip_forwarding
import rego.v1

deny contains res if {
	input.type == "azurerm_network_interface"
	vals := [v |
		c1 := input.attributes["ip_forwarding_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Network interface forwards IP traffic"])}
}
