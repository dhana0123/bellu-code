# METADATA
# title: "MariaDB server does not enforce SSL"
# custom:
#   id: iac.azure.mariadb-ssl-not-enforced
#   severity: high
#   description: "MariaDB server does not enforce SSL. Connections can be made without TLS."
#   resolution: "Set ssl_enforcement_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.mariadb_ssl_not_enforced
import rego.v1

deny contains res if {
	input.type == "azurerm_mariadb_server"
	vals := [v |
		c1 := input.attributes["ssl_enforcement_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["ssl_enforcement_enabled"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "MariaDB server does not enforce SSL"])}
}

deny contains res if {
	input.type == "azurerm_mariadb_server"
	vals := [v |
		c1 := input.attributes["ssl_enforcement_enabled"]
		v := c1
		v != null
	]
	not input.unknown_keys["ssl_enforcement_enabled"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "MariaDB server does not enforce SSL"])}
}
