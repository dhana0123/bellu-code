# METADATA
# title: "PostgreSQL server has no infrastructure encryption"
# custom:
#   id: iac.azure.postgresql-no-infrastructure-encryption
#   severity: low
#   description: "PostgreSQL server has no infrastructure encryption. Data is encrypted once instead of twice."
#   resolution: "Set infrastructure_encryption_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.postgresql_no_infrastructure_encryption
import rego.v1

deny contains res if {
	input.type == "azurerm_postgresql_server"
	vals := [v |
		c1 := input.attributes["infrastructure_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["infrastructure_encryption_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL server has no infrastructure encryption"])}
}

deny contains res if {
	input.type == "azurerm_postgresql_server"
	vals := [v |
		c1 := input.attributes["infrastructure_encryption_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["infrastructure_encryption_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL server has no infrastructure encryption"])}
}
