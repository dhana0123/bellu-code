# METADATA
# title: "VM has no encryption at host"
# custom:
#   id: iac.azure.vm-no-host-encryption
#   severity: low
#   description: "VM has no encryption at host. Temp disks and caches are not encrypted."
#   resolution: "Set encryption_at_host_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.vm_no_host_encryption
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine"}
	vals := [v |
		c1 := input.attributes["encryption_at_host_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["encryption_at_host_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "VM has no encryption at host"])}
}

deny contains res if {
	input.type in {"azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine"}
	vals := [v |
		c1 := input.attributes["encryption_at_host_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["encryption_at_host_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "VM has no encryption at host"])}
}
