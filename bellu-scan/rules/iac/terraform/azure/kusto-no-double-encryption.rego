# METADATA
# title: "Kusto cluster has no double encryption"
# custom:
#   id: iac.azure.kusto-no-double-encryption
#   severity: low
#   description: "Kusto cluster has no double encryption. Data is encrypted once."
#   resolution: "Set double_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.kusto_no_double_encryption
import rego.v1

deny contains res if {
	input.type == "azurerm_kusto_cluster"
	vals := [v |
		c1 := input.attributes["double_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["double_encryption_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Kusto cluster has no double encryption"])}
}

deny contains res if {
	input.type == "azurerm_kusto_cluster"
	vals := [v |
		c1 := input.attributes["double_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["double_encryption_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Kusto cluster has no double encryption"])}
}
