# METADATA
# title: "Kusto cluster disk encryption is off"
# custom:
#   id: iac.azure.kusto-no-disk-encryption
#   severity: medium
#   description: "Kusto cluster disk encryption is off. Data at rest is not encrypted."
#   resolution: "Set disk_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.kusto_no_disk_encryption
import rego.v1

deny contains res if {
	input.type == "azurerm_kusto_cluster"
	vals := [v |
		c1 := input.attributes["disk_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["disk_encryption_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Kusto cluster disk encryption is off"])}
}

deny contains res if {
	input.type == "azurerm_kusto_cluster"
	vals := [v |
		c1 := input.attributes["disk_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["disk_encryption_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Kusto cluster disk encryption is off"])}
}
