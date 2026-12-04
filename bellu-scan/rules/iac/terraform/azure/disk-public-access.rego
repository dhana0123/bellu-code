# METADATA
# title: "Managed disk allows access from all networks"
# custom:
#   id: iac.azure.disk-public-access
#   severity: medium
#   description: "Managed disk allows access from all networks. The disk can be exported over the internet."
#   resolution: "Set network_access_policy = DenyAll or AllowPrivate."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.azure.disk_public_access
import rego.v1

deny contains res if {
	input.type == "azurerm_managed_disk"
	vals := [v |
		c1 := input.attributes["network_access_policy"]
		v := c1
		v != null
	]
	some v in vals
	v in {"AllowAll"}
	res := {"msg": sprintf("%s: %s", [input.address, "Managed disk allows access from all networks"])}
}
