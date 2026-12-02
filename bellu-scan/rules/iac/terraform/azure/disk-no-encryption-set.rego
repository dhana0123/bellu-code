# METADATA
# title: "Managed disk has no disk encryption set"
# custom:
#   id: iac.azure.disk-no-encryption-set
#   severity: low
#   description: "Managed disk has no disk encryption set. The disk uses a platform key."
#   resolution: "Set disk_encryption_set_id."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.disk_no_encryption_set
import rego.v1

deny contains res if {
	input.type == "azurerm_managed_disk"
	vals := [v |
		c1 := input.attributes["disk_encryption_set_id"]
		v := c1
		v != null
	]
	not input.unknown_keys["disk_encryption_set_id"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Managed disk has no disk encryption set"])}
}
