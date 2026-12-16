# METADATA
# title: "MySQL server has no geo-redundant backup"
# custom:
#   id: iac.azure.mysql-no-geo-backup
#   severity: low
#   description: "MySQL server has no geo-redundant backup. A regional outage can lose backups."
#   resolution: "Set geo_redundant_backup_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.azure.mysql_no_geo_backup
import rego.v1

deny contains res if {
	input.type == "azurerm_mysql_server"
	vals := [v |
		c1 := input.attributes["geo_redundant_backup_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["geo_redundant_backup_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "MySQL server has no geo-redundant backup"])}
}

deny contains res if {
	input.type == "azurerm_mysql_server"
	vals := [v |
		c1 := input.attributes["geo_redundant_backup_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["geo_redundant_backup_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "MySQL server has no geo-redundant backup"])}
}
