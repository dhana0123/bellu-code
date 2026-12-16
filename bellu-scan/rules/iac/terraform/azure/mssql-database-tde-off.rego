# METADATA
# title: "SQL database transparent encryption is off"
# custom:
#   id: iac.azure.mssql-database-tde-off
#   severity: high
#   description: "SQL database transparent encryption is off. Data files are stored unencrypted."
#   resolution: "Set transparent_data_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.azure.mssql_database_tde_off
import rego.v1

deny contains res if {
	input.type == "azurerm_mssql_database"
	vals := [v |
		c1 := input.attributes["transparent_data_encryption_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "SQL database transparent encryption is off"])}
}
