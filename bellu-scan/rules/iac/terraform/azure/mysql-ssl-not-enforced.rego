# METADATA
# title: "MySQL server does not enforce SSL"
# custom:
#   id: iac.azure.mysql-ssl-not-enforced
#   severity: high
#   description: "MySQL server does not enforce SSL. Connections can be made without TLS."
#   resolution: "Set ssl_enforcement_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.mysql_ssl_not_enforced
import rego.v1

deny contains res if {
	input.type == "azurerm_mysql_server"
	vals := [v |
		c1 := input.attributes["ssl_enforcement_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["ssl_enforcement_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "MySQL server does not enforce SSL"])}
}

deny contains res if {
	input.type == "azurerm_mysql_server"
	vals := [v |
		c1 := input.attributes["ssl_enforcement_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["ssl_enforcement_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "MySQL server does not enforce SSL"])}
}
