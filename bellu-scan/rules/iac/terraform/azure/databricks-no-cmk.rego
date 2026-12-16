# METADATA
# title: "Databricks workspace has no customer managed key"
# custom:
#   id: iac.azure.databricks-no-cmk
#   severity: low
#   description: "Databricks workspace has no customer managed key. Notebook data uses a platform key."
#   resolution: "Set customer_managed_key_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.databricks_no_cmk
import rego.v1

deny contains res if {
	input.type == "azurerm_databricks_workspace"
	vals := [v |
		c1 := input.attributes["customer_managed_key_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["customer_managed_key_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Databricks workspace has no customer managed key"])}
}

deny contains res if {
	input.type == "azurerm_databricks_workspace"
	vals := [v |
		c1 := input.attributes["customer_managed_key_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["customer_managed_key_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Databricks workspace has no customer managed key"])}
}
