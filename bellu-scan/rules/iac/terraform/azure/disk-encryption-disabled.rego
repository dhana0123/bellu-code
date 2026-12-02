# METADATA
# title: "Managed disk encryption settings are disabled"
# custom:
#   id: iac.azure.disk-encryption-disabled
#   severity: high
#   description: "Managed disk encryption settings are disabled. Data on the disk is not encrypted by the disk encryption service."
#   resolution: "Set encryption_settings.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:2.2", "PCI-DSS:3.5", "SOC2:CC6.1", "SOC2:CC7.1"]
package bellu.iac.azure.disk_encryption_disabled
import rego.v1

deny contains res if {
	input.type == "azurerm_managed_disk"
	vals := [v |
		c1 := input.attributes["encryption_settings"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Managed disk encryption settings are disabled"])}
}
